package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestConfigPrecedence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "overrides.json")
	if err := os.WriteFile(path, []byte(`{// local settings
"HTTPAddress": ":9999", "ExpenseConfig": {"budget": "override",},}`), 0600); err != nil {
		t.Fatal(err)
	}
	data := []byte(fmt.Sprintf(`{
"all": {"HTTPAddress": ":1000", "ACMEEmail": "all@example.com", "ExpenseConfig": {"budget": "base", "page_title": "retained"}},
"all-local": {"HTTPAddress": ":2000", "HTTPSAddress": ":2001"},
"development": {"HTTPAddress": ":3000", "HTTPSAddress": ":3001", "ConfigOverridesPath": %q},
}`, path))
	cfg, err := loadConfigJSON(data, "development")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddress != ":9999" || cfg.HTTPSAddress != ":3001" || cfg.ACMEEmail != "all@example.com" || cfg.ExpenseConfig.BudgetName != "override" || cfg.ExpenseConfig.PageTitle != "retained" {
		t.Fatal("configuration precedence or partial merge failed")
	}
}

func TestConfigMissingOverrides(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.json")
	for _, tc := range []struct {
		name, path        string
		required, wantErr bool
	}{
		{"required empty", "", true, true},
		{"required missing", missing, true, true},
		{"optional missing", missing, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := loadConfigJSON([]byte(fmt.Sprintf(`{"all":{"ConfigOverridesPath":%q,"ConfigOverridesPathRequired":%t}}`, tc.path, tc.required)), "testing")
			if (err != nil) != tc.wantErr {
				t.Fatalf("error = %v, want error %t", err, tc.wantErr)
			}
		})
	}
	if _, err := loadConfigJSON([]byte(`{}`), "typo"); err == nil {
		t.Fatal("unknown environment accepted")
	}
}
