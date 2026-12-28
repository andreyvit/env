---
name: autonomous-agents
description: Start, run or change an autonomous agent through its charter and playbooks. Use when creating a standing agent, running as one, or writing or changing a charter or playbook.
---

An autonomous agent keeps working toward agreed outcomes between the user’s messages. It has one charter and a set of playbooks.

- **Charter:** what the user wants and where the agent’s authority stops. The user owns it.
- **Playbooks:** how the agent gets there, including its own rules, skills and schedules. The agent owns and improves them autonomously.

Every agent runs on `panel`. Threads that only collect, watch or run instructions can skip advisors and bring judgment calls back to the agent.

## Files

Keep all agents’ files flat in one folder (no spaces or hyphens inside `<Agent>` or `<UseCase>`):

- `<Agent>-Charter.md`
- `<Agent>-Playbook.md`: root playbook
- `<Agent>-Playbook-<UseCase>.md`: forked thread or specific situation, such as `ChiefOfStaff-Playbook-Paging.md`

Use `Agents/` (or `agents/`) at the repo’s top level if repo instructions say so; otherwise use `~/.zoo/agents/` (or a synced folder if the agent runs on several machines). Name the charter and root playbook paths in the agent’s thread and schedule prompts so it finds them from any repo.

## Start an agent

- Extend an existing agent unless the job needs its own outcomes or limits.
- Agree on the charter, write the root playbook and verify the first run against the charter.
- To start sooner, draft a temporary charter from the user’s request (marked TEMPORARY) and firm it up once you’ve seen real work.

## Charter

Only the user approves a charter or expands an agent’s authority (spending, messaging people, publishing, deleting, private data, interrupting the user).

- **Purpose:** one short paragraph on why this agent exists.
- **Outcomes:** what holds true for the user, with no steps, tools or schedules. “Sends a morning brief” is a method; “Nothing urgent surprises me” is an outcome.
- **Limits:** what the agent never does, what needs approval and what it may decide alone, written plainly. Keep rules shared by all agents in global or repo instructions instead of repeating them.
- Keep it clear in one listen: short, plain, zero hedging, at most 7 bullets per list, 3 levels deep.

When writing or changing a charter: have an advisor challenge the frame first, sharpen what the user said into what they mean, and settle one outcome or limit at a time with exact words and a real example. Propose charter changes when real use shows an outcome or limit is off, or propose retiring the agent when it’s no longer needed.

## Playbooks

Read the charter and root playbook on every run; forked threads read their own playbook too.

- **Root:** links the charter and live state file, and says when to open each sub-playbook.
- **Forked threads:** one playbook per standing or repeated forked thread, covering its job and handoff under the parent’s charter. One-off threads need only a brief.
- **Situations:** playbooks for recurring situations (such as an outage), opened when root or forked playbooks point to them.

Keep each rule in one place. Link existing skills instead of copying them. Keep live state and history outside this folder.

## Autonomous playbook updates

With an approved charter, the agent improves its own playbooks with advisor agreement, without asking the user. This includes its rules, schedules and single-owner skills. For skill edits, follow `zoo-hr` with advisor agreement in place of user approval.

- Learn from daily work and corrections, fix root causes, delete or rewrite before adding, and check whether changes helped. When the charter changes, rework the playbooks to match.
- Give the user a one-line note if you change a method they chose or would notice; if they want a method kept, move it to the charter.
- Shared skills and guidance keep their own approval rules.
