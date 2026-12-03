package main

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

const (
	desktopFolder   = "Desktop"
	downloadsFolder = "Downloads"
	archiveRoot     = "pcloud:Andrey/Screenshots"
	rclonePath      = "/opt/homebrew/bin/rclone"
	retention       = 72 * time.Hour
	settleTime      = time.Minute
	maxDownload     = 100_000_000
	maxArchive      = 100_000_000
)

var (
	screenshotName = regexp.MustCompile(`(?i)^(screen ?shot \d{4}-\d{2}-\d{2} at |simulator screen ?shot - .+ - \d{4}-\d{2}-\d{2} at |(?:ios )?simulator screen ?shot (?:\d{1,2} [a-z]{3} \d{4} |[a-z]{3} \d{1,2}, \d{4}, ))`)
	recordingName  = regexp.MustCompile(`(?i)^screen recording (?:.* )?\d{4}-\d{2}-\d{2} at `)
)

var failures int

type fileSnapshot struct {
	source string
	info   os.FileInfo
}

type action struct {
	source      string
	description string
	apply       func(context.Context) error
}

func main() {
	home := must(os.UserHomeDir())
	preview := flag.Bool("preview", false, "print the proposed operations without making changes")
	flag.Parse()
	if flag.NArg() != 0 {
		log.Fatalf("unexpected positional arguments")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if !*preview {
		lock := must(lockRun())
		if lock == nil {
			return
		}
		defer lock.Close()
	}

	if *preview {
		fmt.Println("Preview")
		fmt.Println()
	}
	failedFiles := make(map[string]bool)
	archiveChecked := false
	archiveUnavailable := false
	printedGroup := false
	for pass := 0; ; pass++ {
		now := time.Now()
		completed := 0
		for _, group := range []struct {
			folder string
			label  string
			plan   func(fileSnapshot) *action
		}{
			{downloadsFolder, "to Trash", func(file fileSnapshot) *action { return planDownload(file, now) }},
			{desktopFolder, "to archive", planScreenCapture},
		} {
			if ctx.Err() != nil {
				log.Print("Cleanup stopped")
				return
			}
			if group.folder == desktopFolder && archiveUnavailable {
				continue
			}
			actions := scan(filepath.Join(home, group.folder), now, failedFiles, group.plan)
			if pass > 0 && len(actions) == 0 {
				continue
			}
			if printedGroup {
				fmt.Println()
			}
			printedGroup = true
			fmt.Printf("~/%s (%d %s)\n", group.folder, len(actions), group.label)
			if !*preview && group.folder == desktopFolder && len(actions) > 0 && !archiveChecked {
				archiveChecked = true
				if _, err := runRclone(ctx, "lsjson", "--stat", archiveRoot); err != nil {
					if ctx.Err() != nil {
						log.Print("Cleanup stopped")
						return
					}
					log.Printf("Check archive: %v", err)
					failures++
					archiveUnavailable = true
					continue
				}
			}
			for _, step := range actions {
				if ctx.Err() != nil {
					log.Print("Cleanup stopped")
					return
				}
				fmt.Printf("  %s\n", step.description)
				if *preview {
					continue
				}
				err := step.apply(ctx)
				if ctx.Err() != nil {
					log.Print("Cleanup stopped")
					return
				}
				if err != nil {
					log.Print(err)
					failures++
					failedFiles[step.source] = true
					continue
				}
				completed++
			}
		}
		if completed == 0 {
			break
		}
	}
	if failures > 0 {
		log.Printf("Total failures: %d", failures)
		os.Exit(1)
	}
}

func must[T any](value T, err error) T {
	if err != nil {
		log.Fatalf("%v", err)
	}
	return value
}

func lockRun() (*os.File, error) {
	cache := must(os.UserCacheDir())
	dir := filepath.Join(cache, "folder-cleanup")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(dir, "run.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if err == nil {
		return lock, nil
	}
	lock.Close()
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return nil, nil
	}
	return nil, err
}

func scan(dir string, now time.Time, failedFiles map[string]bool, plan func(fileSnapshot) *action) []action {
	entries, err := os.ReadDir(dir)
	if err != nil {
		log.Printf("Scan failed: %v", err)
		failures++
		return nil
	}
	var actions []action
	for _, entry := range entries {
		if !entry.Type().IsRegular() || skipName(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			log.Print(err)
			failures++
			continue
		}
		stat := info.Sys().(*syscall.Stat_t)
		created := time.Unix(stat.Birthtimespec.Unix())
		changed := time.Unix(stat.Ctimespec.Unix())
		if now.Sub(created) < retention || now.Sub(info.ModTime()) < settleTime || now.Sub(changed) < settleTime {
			continue
		}
		file := fileSnapshot{source: filepath.Join(dir, entry.Name()), info: info}
		if failedFiles[file.source] {
			continue
		}
		if step := plan(file); step != nil {
			step.source = file.source
			actions = append(actions, *step)
		}
	}
	return actions
}

func planDownload(file fileSnapshot, now time.Time) *action {
	stat := file.info.Sys().(*syscall.Stat_t)
	changed := time.Unix(stat.Ctimespec.Unix())
	if file.info.Size() >= maxDownload || now.Sub(file.info.ModTime()) < retention || now.Sub(changed) < retention {
		return nil
	}
	return &action{
		description: file.info.Name() + " => Trash",
		apply:       func(ctx context.Context) error { return trashUnchanged(ctx, file) },
	}
}

func planScreenCapture(file fileSnapshot) *action {
	if file.info.Size() > maxArchive || !isScreenCapture(file.info.Name()) {
		return nil
	}
	stat := file.info.Sys().(*syscall.Stat_t)
	created := time.Unix(stat.Birthtimespec.Unix())
	folder := archiveRoot + "/" + created.Local().Format("2006-01")
	name := file.info.Name()
	return &action{
		description: fmt.Sprintf("%s => %s", name, folder),
		apply: func(ctx context.Context) error {
			if err := uploadCapture(ctx, file, folder+"/"+name); err != nil {
				return err
			}
			return trashUnchanged(ctx, file)
		},
	}
}

func isScreenCapture(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".heic", ".png", ".jpg", ".jpeg", ".tif", ".tiff", ".pdf":
		return screenshotName.MatchString(name)
	case ".mov", ".mp4":
		return recordingName.MatchString(name)
	default:
		return false
	}
}

func skipName(name string) bool {
	name = strings.ToLower(name)
	return strings.HasPrefix(name, ".") ||
		strings.HasSuffix(name, ".download") ||
		strings.HasSuffix(name, ".crdownload") ||
		strings.HasSuffix(name, ".part") ||
		strings.HasSuffix(name, ".partial")
}

func uploadCapture(ctx context.Context, file fileSnapshot, destination string) error {
	if err := checkUnchanged(file); err != nil {
		return err
	}
	sum, err := fileSHA1(file.source)
	if err != nil {
		return err
	}
	if _, err := runRclone(ctx, "copyto", "--ignore-existing", file.source, destination); err != nil {
		return err
	}
	output, err := runRclone(ctx, "lsjson", "--stat", "--hash-type", "SHA1", destination)
	if err != nil {
		return err
	}
	var remote struct {
		Size   int64
		Hashes map[string]string
		IsDir  bool
	}
	if err := json.Unmarshal(output, &remote); err != nil {
		return fmt.Errorf("read archive metadata for %q: %w", destination, err)
	}
	if remote.IsDir || remote.Size != file.info.Size() || !strings.EqualFold(remote.Hashes["sha1"], sum) {
		return fmt.Errorf("size or SHA-1 mismatch for %q", destination)
	}
	return nil
}

func runRclone(ctx context.Context, args ...string) ([]byte, error) {
	target := args[len(args)-1]
	args = append(args, "--retries", "1", "--low-level-retries", "2", "--contimeout", "10s", "--timeout", "30s")
	cmd := exec.CommandContext(ctx, rclonePath, args...)
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 10 * time.Second
	output, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return nil, fmt.Errorf("rclone %s %q: %w: %s", args[0], target, err, strings.TrimSpace(string(exit.Stderr)))
		}
		return nil, fmt.Errorf("run rclone: %w", err)
	}
	return output, nil
}

func fileSHA1(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha1.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func checkUnchanged(file fileSnapshot) error {
	current, err := os.Lstat(file.source)
	if err != nil {
		return err
	}
	if !os.SameFile(current, file.info) || current.Size() != file.info.Size() ||
		!current.ModTime().Equal(file.info.ModTime()) ||
		current.Sys().(*syscall.Stat_t).Ctimespec != file.info.Sys().(*syscall.Stat_t).Ctimespec {
		return fmt.Errorf("%q changed since the scan", file.source)
	}
	return nil
}

func trashUnchanged(ctx context.Context, file fileSnapshot) error {
	if err := checkUnchanged(file); err != nil {
		return err
	}
	absolute, err := filepath.Abs(file.source)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if output, err := exec.Command("/usr/bin/trash", "-s", absolute).CombinedOutput(); err != nil {
		return fmt.Errorf("Trash %q: %w: %s", file.source, err, strings.TrimSpace(string(output)))
	}
	return nil
}
