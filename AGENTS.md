# stewlab/ws — Agent Guidelines & Branching Policy

## ⛔ CRITICAL MANDATE — BRANCH PROTECTION & FEATURE BRANCH WORKFLOW

**AGENTS MUST NEVER COMMIT OR MERGE DIRECTLY INTO `main` UNDER ANY CIRCUMSTANCES.**

1. **NO DIRECT COMMITS OR MERGES TO `main`**:
   - `main` is protected and will be locked down when public.
   - **NEVER** commit directly to `main`.
   - **NEVER** merge feature branches into `main` (neither fast-forward nor `--no-ff`).
   - Merging into `main` is strictly reserved for the repository owner / public PR CI.

2. **ALL WORK ON FEATURE BRANCHES**:
   - Always create and work on dedicated feature branches (`feat/*`, `fix/*`, `chore/*`).
   - Commit all code, documentation, and test changes to the feature branch.
   - Leave the feature branch checked out upon completion.

3. **NEVER USE DESTRUCTIVE SHELL OR GIT COMMANDS**:
   - **NEVER** use `rm` or `rm -rf` — always use `trash`.
   - **NEVER** rewrite git history (`git reset --hard`, `git commit --amend`, `git rebase`, `git push --force`).
