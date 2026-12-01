#!/usr/bin/env bash
set -euo pipefail

notes_file="$RUNNER_TEMP/release-notes-draft.md"
# Recheck the remote tag after the builds, peeling annotated tags to their commit.
ref="refs/tags/$RELEASE_TAG"
refs=$(git ls-remote --exit-code origin "$ref" "$ref^{}")
tag_sha=$(awk -v ref="$ref" '$2 == ref { raw=$1 } $2 == ref "^{}" { peeled=$1 }
  END { print (peeled ? peeled : raw) }' <<< "$refs")
if [[ "$tag_sha" != "$SOURCE_SHA" ]]; then
  printf 'Remote tag %s points to %s, expected %s\n' "$RELEASE_TAG" "$tag_sha" "$SOURCE_SHA" >&2
  exit 1
fi

# The authenticated releases list includes drafts. A failed lookup must abort.
pages=$(gh api --paginate 'repos/{owner}/{repo}/releases?per_page=100')
release_id=$(jq -ser --arg tag "$RELEASE_TAG" '
  if length == 0 or any(.[]; type != "array") then
    error("Unexpected release list")
  else
    [.[][] | select(.tag_name == $tag)] |
    if length == 0 then "new"
    elif length != 1 then error("Multiple releases match " + $tag)
    elif .[0].draft != true then error("Release already published: " + $tag)
    elif (.[0].id | type) != "number" then error("Missing release ID")
    else .[0].id end
  end' <<< "$pages")

if [[ "$release_id" == new ]]; then
  gh release create "$RELEASE_TAG" --draft --prerelease --verify-tag --target "$SOURCE_SHA" \
    --title "Source + Compose $RELEASE_TAG" --notes-file "$notes_file"
else
  updated=$(gh api --method PATCH "repos/{owner}/{repo}/releases/$release_id" \
    -f "tag_name=$RELEASE_TAG" -f "target_commitish=$SOURCE_SHA" -F prerelease=true -F "body=@$notes_file")
  if ! jq -e --arg tag "$RELEASE_TAG" --arg sha "$SOURCE_SHA" \
    '.draft == true and .tag_name == $tag and .target_commitish == $sha' <<< "$updated" > /dev/null; then
    printf 'Release %s did not return the expected draft tag and source SHA\n' "$release_id" >&2
    exit 1
  fi
fi
