#!/usr/bin/env bash
set -euo pipefail

# Release the host CLI or the SDK module in two steps.
#
#   scripts/create-release.sh [--dry-run] cli|sdk
#       Writes the changelog (and VERSION for cli) and commits it. The next
#       version comes from the Conventional Commits since the last tag.
#       For cli, the commit also refreshes nix/vendor-hash, so the Nix
#       flake builds the release. This step needs `nix` on PATH.
#       Push the commit, or open a pull request when main is protected.
#
#   scripts/create-release.sh tag cli|sdk
#       Run on the merged commit: tags HEAD with the version from VERSION
#       (cli) or the top of sdk/CHANGELOG.md (sdk). HEAD MUST be on
#       origin/main, so the tag is never on a squashed-away commit. Push
#       with `git push origin <tag>`.
#
#   scripts/create-release.sh check [--tag <tag>] cli
#       Verifies VERSION matches the top heading of CHANGELOG.md. With
#       --tag, verifies VERSION also matches the given release tag.
#
# cli: tag vX.Y.Z, VERSION, changelog CHANGELOG.md, commits outside sdk/.
# sdk: tag sdk/vX.Y.Z, changelog sdk/CHANGELOG.md, commits under sdk/.
# A v* tag runs release.yml. An sdk/v* tag publishes through the Go proxy.

main() {
    local dry_run=false mode=changelog component="" expected_tag=""
    while [ $# -gt 0 ]; do
        case "$1" in
            --dry-run) dry_run=true ;;
            --tag)
                [ $# -ge 2 ] || die "--tag requires an argument"
                expected_tag="$2"
                shift
                ;;
            --tag=*) expected_tag="${1#--tag=}" ;;
            tag) mode=tag ;;
            check) mode=check ;;
            cli|sdk) component="$1" ;;
            *) die "unknown argument $1" ;;
        esac
        shift
    done
    [ -n "$component" ] || die "usage: $0 [--dry-run] [tag|check [--tag <tag>]] cli|sdk"

    local tag_prefix changelog version_file=""
    local -a paths
    case "$component" in
        cli)
            tag_prefix="v"
            changelog="CHANGELOG.md"
            version_file="VERSION"
            paths=(--exclude-path "sdk/**")
            ;;
        sdk)
            tag_prefix="sdk/v"
            changelog="sdk/CHANGELOG.md"
            paths=(--include-path "sdk/**")
            ;;
    esac
    # --tag-pattern is an unanchored regex. Anchor it so v* does not match sdk/v*.
    local tag_pattern="^${tag_prefix}[0-9]"

    case "$mode" in
        changelog) changelog "$dry_run" "$tag_prefix" "$changelog" "$version_file" "$tag_pattern" "${paths[@]}" ;;
        tag) tag_head "$tag_prefix" "$changelog" "$version_file" ;;
        check) check_version "$tag_prefix" "$changelog" "$version_file" "$expected_tag" ;;
    esac
}

changelog() {
    local dry_run="$1" tag_prefix="$2" changelog="$3" version_file="$4" tag_pattern="$5"
    shift 5
    local -a paths=("$@")

    # Use --unreleased for the version and for the changelog. A full run drops
    # a tag when the path filter excludes the tagged commit. The dropped
    # release then merges into the next one.
    local next
    if [ -z "$(git tag -l "${tag_prefix}*")" ]; then
        next="${tag_prefix}${INITIAL_VERSION:-0.1.0}"
    else
        next=$(git cliff --unreleased --bumped-version "${paths[@]}" --tag-pattern "$tag_pattern")
    fi
    [ -n "$next" ] || die "git-cliff did not propose a version"
    [ -z "$(git tag -l "$next")" ] || die "no commits to release since $next"

    if [ "$dry_run" = true ]; then
        echo "Next version: $next"
        echo ""
        git cliff --unreleased --tag "$next" "${paths[@]}" --tag-pattern "$tag_pattern" --strip header
        return 0
    fi

    git diff-index --quiet HEAD -- || die "the working tree has uncommitted changes"
    if [ "$component" = cli ]; then
        command -v nix >/dev/null 2>&1 || die "nix is required to refresh nix/vendor-hash"
    fi
    local -a target=(--output "$changelog")
    [ ! -f "$changelog" ] || target=(--prepend "$changelog")
    git cliff --unreleased --tag "$next" "${paths[@]}" --tag-pattern "$tag_pattern" "${target[@]}"
    if [ -n "$version_file" ]; then
        printf '%s\n' "${next#"$tag_prefix"}" > "$version_file"
        git add "$changelog" "$version_file"
    else
        git add "$changelog"
    fi
    if [ "$component" = cli ]; then
        vendor_hash
        git add nix/vendor-hash
    fi
    git commit -m "chore(release): release $next"

    if [ -n "$version_file" ]; then
        echo "Updated $changelog and $version_file for $next."
    else
        echo "Updated $changelog for $next."
    fi
    echo "Merge this commit into main, then run: $0 tag ${component}"
}

check_version() {
    local tag_prefix="$1" changelog="$2" version_file="$3" expected_tag="$4"
    [ -n "$version_file" ] || die "check mode requires a component with a version file"
    [ -f "$version_file" ] || die "missing $version_file"
    [ -f "$changelog" ] || die "missing $changelog"

    local version changelog_version
    version=$(tr -d '[:space:]' < "$version_file")
    [ -n "$version" ] || die "$version_file is empty"

    changelog_version=$(sed -n 's/^## \[\([0-9][^]]*\)\].*/\1/p' "$changelog" | head -n 1)
    [ -n "$changelog_version" ] || die "no version heading in $changelog"
    [ "$version" = "$changelog_version" ] || die "$version_file ($version) does not match $changelog ($changelog_version)"

    if [ -n "$expected_tag" ]; then
        case "$expected_tag" in
            "${tag_prefix}"*) ;;
            *) die "tag ($expected_tag) does not start with $tag_prefix" ;;
        esac
        local tag_version="${expected_tag#"$tag_prefix"}"
        [ "$version" = "$tag_version" ] || die "$version_file ($version) does not match tag $expected_tag ($tag_version)"
    fi
}

# Writes the Nix vendorHash for the current go.sum to nix/vendor-hash.
# A build with a placeholder hash fails and prints the correct hash.
vendor_hash() {
    command -v nix >/dev/null 2>&1 || die "nix is required to refresh nix/vendor-hash"
    local placeholder="sha256-AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
    local before got
    before=$(cat nix/vendor-hash)
    echo "$placeholder" > nix/vendor-hash
    got=$(nix --extra-experimental-features "nix-command flakes" build --no-link .#lfed.goModules 2>&1 | sed -n 's/^ *got: *\(sha256-[A-Za-z0-9+/=]*\)$/\1/p' | head -n 1) || true
    if [ -z "$got" ]; then
        echo "$before" > nix/vendor-hash
        die "could not compute vendorHash; run: nix build .#lfed.goModules"
    fi
    echo "$got" > nix/vendor-hash
    if [ "$got" = "$before" ]; then
        echo "nix/vendor-hash is unchanged."
    else
        echo "Updated nix/vendor-hash."
    fi
}

tag_head() {
    local tag_prefix="$1" changelog="$2" version_file="$3"
    local version tag
    if [ -n "$version_file" ]; then
        check_version "$tag_prefix" "$changelog" "$version_file" ""
        version=$(tr -d '[:space:]' < "$version_file")
    else
        version=$(sed -n 's/^## \[\([0-9][^]]*\)\].*/\1/p' "$changelog" | head -n 1)
        [ -n "$version" ] || die "no version heading in $changelog"
    fi
    tag="${tag_prefix}${version}"

    git diff-index --quiet HEAD -- || die "the working tree has uncommitted changes"
    git fetch -q origin main
    git merge-base --is-ancestor HEAD origin/main || die "HEAD is not on origin/main; check out the merged commit"
    [ -z "$(git tag -l "$tag")" ] || die "tag $tag exists"
    git tag "$tag" -m "Release $tag"

    echo "Created tag $tag on $(git rev-parse --short HEAD)."
    echo "Run 'git push origin $tag' to publish."
}

die() { echo "create-release.sh: $*" >&2; exit 1; }

main "$@"
