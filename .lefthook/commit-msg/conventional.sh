#!/bin/sh
# commit-msg hook: the subject must follow Conventional Commits, with the
# types the CI pull-request title check accepts (see .github/workflows/ci.yml).
# Merge commits, reverts and rebase fixup/squash/amend lines pass as they are.

msg_file="$1"
subject=$(head -n 1 "$msg_file")

case "$subject" in
  Merge*|Revert\ *|fixup!*|squash!*|amend!*)
    exit 0
    ;;
esac

pattern='^(feat|fix|perf|security|ui|docs|chore|test|ci|refactor|build|style|revert)(\([a-z0-9._/-]+\))?!?: .+'

if ! printf '%s\n' "$subject" | grep -Eq "$pattern"; then
  echo "commit-msg: the subject must follow Conventional Commits" >&2
  echo "  <type>(<scope>): <subject>" >&2
  echo "  types: feat fix perf security ui docs chore test ci refactor build style revert" >&2
  echo "  got:   $subject" >&2
  exit 1
fi
