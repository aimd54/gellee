#!/usr/bin/env bats
# Copyright The gellee Authors
# SPDX-License-Identifier: Apache-2.0

load helper

setup_file() {
  export GELLEE_TEST_BIN="$BATS_FILE_TMPDIR/bin"
  (cd "$BATS_TEST_DIRNAME/.." && go build -o "$GELLEE_TEST_BIN/gellee" ./cmd/gellee)
}

setup() {
  common_setup
  PATH="$GELLEE_TEST_BIN:$PATH"
  T="$BATS_TEST_TMPDIR/session.jsonl"
}

# turns <context>...: a transcript with one assistant turn per argument,
# each reading that many tokens from the cache.
turns() {
  local i=0 c
  : >"$T"
  for c in "$@"; do
    i=$((i + 1))
    printf '{"type":"assistant","timestamp":"2026-11-10T10:00:00Z","message":{"id":"m%d","model":"a","usage":{"input_tokens":0,"output_tokens":1,"cache_creation_input_tokens":0,"cache_read_input_tokens":%d}}}\n' \
      "$i" "$c" >>"$T"
  done
}

prompt() {
  printf '{"transcript_path":"%s","hook_event_name":"UserPromptSubmit"}' "$1" |
    gellee-prompt
}

@test "warns once the last turn passes the default threshold" {
  turns 1000 162000
  run prompt "$T"
  [ "$status" -eq 0 ]
  msg="gellee: the context holds 162k tokens, past 150k. Finish the step in hand, then run /handoff and /clear."
  [ "$(field .hookSpecificOutput.additionalContext "$output")" = "$msg" ]
  [ "$(field .hookSpecificOutput.hookEventName "$output")" = UserPromptSubmit ]
  [ "$(field .systemMessage "$output")" = "$msg" ]
}

@test "prints nothing at or below the threshold" {
  turns 200000 150000
  run prompt "$T"
  [ "$status" -eq 0 ]
  [ "$output" = "" ]
}

@test "reads the threshold from context_warn" {
  printf 'context_warn=50000\n' >>"$GELLEE_STATE/config"
  turns 60000
  run prompt "$T"
  [ "$status" -eq 0 ]
  [[ "$(field .systemMessage "$output")" == *"holds 60k tokens, past 50k."* ]]
}

@test "falls back to the default on a threshold that is not a number" {
  printf 'context_warn=lots\n' >>"$GELLEE_STATE/config"
  turns 140000
  run prompt "$T"
  [ "$output" = "" ]
  turns 160000
  run prompt "$T"
  [[ "$(field .systemMessage "$output")" == *"past 150k."* ]]
}

@test "stays silent and succeeds without a transcript, a config or the binary" {
  run prompt "$BATS_TEST_TMPDIR/missing.jsonl"
  [ "$status" -eq 0 ]
  [ "$output" = "" ]

  turns 200000
  rm "$GELLEE_STATE/config"
  run prompt "$T"
  [ "$status" -eq 0 ]
  [ "$output" = "" ]

  common_setup
  bare="$BATS_TEST_TMPDIR/bare"
  mkdir -p "$bare/bin" "$bare/lib"
  command cp -f "$REPO_ROOT/bin/gellee-prompt" "$bare/bin/"
  command cp -f "$REPO_ROOT/lib/gellee.sh" "$bare/lib/"
  PATH="$bare/bin:$(dirname "$(command -v jq)"):/usr/bin:/bin"
  hash -r
  run command -v gellee
  [ "$status" -ne 0 ]
  run prompt "$T"
  [ "$status" -eq 0 ]
  [ "$output" = "" ]
}

@test "succeeds on input that is not JSON" {
  run gellee-prompt <<<"not json"
  [ "$status" -eq 0 ]
  [ "$output" = "" ]
}
