#!/usr/bin/env bash
# human-review-checklist.sh - validate and render the human UI review checklist
# (SDLC-HOOK-16).
#
# A code-implementation result that sets human_review_required to true carries a
# structured human_review_checklist. The agent result is untrusted model output,
# so the trusted post-script re-checks the checklist here independently of the
# JSON Schema (the human recovery path does not re-run the schema) and renders
# the comment itself. The heading, start commands, and final label-removal item
# are fixed in this file; the agent supplies only the review items.
#
# Every function is deterministic and free of network and label writes, so the
# unit tests exercise the real code. Requires jq.

# Used by post-lifecycle.sh, which sources this file.
# shellcheck disable=SC2034
HUMAN_REVIEW_CHECKLIST_MARKER="<!-- fullsend:human-review-checklist -->"

# jq definitions shared by validation and rendering. The rules mirror
# $defs.checklistPath and $defs.checklistVerify in
# .fullsend/schemas/code-implementation-result.schema.json. The single quotes
# are intentional: $name and friends are jq variables, not shell expansions.
# shellcheck disable=SC2016
_HRC_JQ_DEFS='
def _text_error($name; $min; $max):
  if type != "string" then "\($name) must be a string"
  elif test("[\r\n]") then "\($name) must be a single line"
  elif (test("\\S") | not) then "\($name) must not be blank"
  elif length < $min then "\($name) must be at least \($min) characters"
  elif length > $max then "\($name) must be at most \($max) characters"
  elif test("<[^<>]*>") then "\($name) contains a placeholder"
  elif test("\\b(TBD|TODO|FIXME)\\b") then "\($name) contains an unresolved marker"
  else empty end;
def _verify_error($name):
  _text_error($name; 10; 500) //
  (if test("^\\s*([Rr]eview|[Cc]heck|[Vv]erify|[Tt]est|[Ll]ook at) (the )?([Uu][Ii]|page|pages|story|stories|change|changes|layout)\\s*\\.?\\s*$")
   then "\($name) is generic; state a concrete, observable review action"
   else empty end);
def _item_errors($section; $fields; $max):
  if has($section) | not then empty
  elif (.[$section] | type) != "array" then "\($section) must be an array"
  elif (.[$section] | length) == 0 then "\($section) must not be empty"
  elif (.[$section] | length) > $max then "\($section) has more than \($max) items"
  else
    .[$section] | to_entries[] | .key as $i | .value |
    if type != "object" then "\($section)[\($i)] must be an object"
    elif (keys - $fields) != [] then "\($section)[\($i)] has unexpected fields"
    else
      ($fields[] as $k |
        if has($k) | not then "\($section)[\($i)].\($k) is required"
        elif $k == "verify" then (.[$k] | _verify_error("\($section)[\($i)].verify"))
        else (.[$k] | _text_error("\($section)[\($i)].\($k)"; 1; 200)) end)
    end
  end;
def checklist_errors:
  if type != "object" then "human_review_checklist must be an object"
  elif (keys - ["app", "storybook"]) != [] then "human_review_checklist has unexpected fields"
  elif (has("app") or has("storybook")) | not then "human_review_checklist needs at least one app or storybook item"
  else
    _item_errors("app"; ["path", "verify"]; 20),
    _item_errors("storybook"; ["story_name", "story_path", "verify"]; 30)
  end;
'

# Print the first problem with the checklist in <result-file> and return 1, or
# return 0 when the checklist is valid. A missing checklist is a problem: the
# caller only validates when human review is required.
human_review_checklist_validate() {
  local result_file="$1" err
  err="$(jq -r "${_HRC_JQ_DEFS}"'
    if has("human_review_checklist") | not then "human_review_checklist is required when human_review_required is true"
    else [.human_review_checklist | checklist_errors] | first // empty end
  ' "${result_file}")" || { echo "human_review_checklist could not be read"; return 1; }
  if [[ -n "${err}" ]]; then
    # Flatten so an untrusted value echoed into the runner log cannot forge a
    # log line (SEC-STD-02).
    printf '%s\n' "${err//[$'\r\n']/ }"
    return 1
  fi
  return 0
}

# Render the checklist comment body for a result whose checklist already passed
# human_review_checklist_validate. The reason is flattened to one line so it
# cannot add headings or break the checklist structure.
human_review_checklist_render() {
  local result_file="$1"
  jq -r '
    def oneline: gsub("[\r\n]+"; " ") | gsub("^\\s+|\\s+$"; "");
    .human_review_checklist as $c |
    (.human_review_reason // "" | oneline) as $why |
    [
      "## Human UI review checklist",
      "",
      (if $why != "" then "**Why human review is needed:** \($why)", "" else empty end),
      (if ($c.app // []) | length > 0 then
        "### In the running app",
        "",
        "1. Start the API: `cd components/api-server && make run-no-auth`",
        "2. In another terminal, from the repository root: `pnpm dev`",
        "3. Open http://127.0.0.1:5173 and verify:",
        ($c.app[] | "   - [ ] **\(.path | oneline)**: \(.verify | oneline)"),
        ""
       else empty end),
      (if ($c.storybook // []) | length > 0 then
        "### In the production Storybook",
        "",
        "1. Start Storybook: `cd components/web-console && pnpm run storybook`",
        "2. Open http://127.0.0.1:6006 and verify:",
        ($c.storybook[] | "   - [ ] **\(.story_path | oneline) > \(.story_name | oneline)**: \(.verify | oneline)"),
        ""
       else empty end),
      "### Finish",
      "",
      "- [ ] Remove `agent/human-review-required` from this pull request and the linked work item after every item above passes."
    ] | join("\n")
  ' "${result_file}"
}
