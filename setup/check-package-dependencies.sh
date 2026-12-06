#!/usr/bin/env bash
set -eu

module=$(go list -m)

check_dependencies() {
  local package=$1 forbidden=$2 dependencies dependency
  dependencies=$(go list -deps -f '{{.ImportPath}}' "./internal/$package")
  while IFS= read -r dependency; do
    case "$dependency" in
      "$module/internal/$package") ;;
      $forbidden)
        printf '%s must not depend on %s\n' "$package" "$dependency" >&2
        return 1
        ;;
    esac
  done <<< "$dependencies"
}

check_dependencies githubrepo "$module/internal/*"
check_dependencies summary "$module/internal/github"

# PR #147 introduces this package.
if [[ -d internal/updatetarget ]]; then
  check_dependencies updatetarget "$module/internal/github"
fi
