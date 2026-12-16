#!/usr/bin/env bash
# Live end-to-end test of the CLI against a real console.
#
#   scripts/live-test.sh <base-url> [results-dir]
#
# Uses the token the CLI already holds (auth login, or INTUIZI_API_TOKEN) and
# the binary in $INTUIZI_BIN (default ./bin/intuizi). Every step logs the
# command, its exit code and the first lines of both streams to results.md in
# the results directory. A failed step does not stop the run: every step runs,
# then cleanup, and the script exits 1 if any step failed, so it can gate a
# scheduled workflow.
#
# It creates and then deletes: a project, three POI audiences (one built from
# a piped --dry-run body, one with the frequency analysis a preview needs),
# two cohorts, an upload, a schedule and two POI submissions, all named
# cli-live-*. It also runs one size estimate, which has no delete: estimates
# never appear in Audience Manager. Cleanup runs from an EXIT trap, so an
# interrupted run still removes what it made: Ctrl-C stops the run once the
# step in flight returns, logs that step as failed, cleans up and exits 130,
# and SIGTERM stops it at once, logs the step it cut short as failed, cleans
# up and exits 143. A Ctrl-C during cleanup fails only the delete in flight:
# cleanup goes on, and the script exits 1. A second Ctrl-C, counting the one
# that stopped the run, logs the delete in flight as failed and abandons
# cleanup with exit 130, leaving the rest for you to delete by name.
# Activations are only ever --dry-run: a real one delivers to an endpoint and
# costs money.
#
# Point it at a test console. The audience build is the slow step; set
# LIVE_WAIT_TIMEOUT (default 20m) if the console is slower than that.
#
# 'activations preview' needs an audience with devices in it, and a test
# console's data can end well before today. LIVE_FREQ_START and LIVE_FREQ_END
# (YYYY-MM-DD) give its --frequency audience a window the console has data
# for, and LIVE_FREQ_BRAND a POI brand id with devices in California in it; by
# default it uses the same recent window and brand as the other audiences.
set -u

BASE=${1:?usage: live-test.sh <base-url> [results-dir]}
OUT=${2:-live-results}
B=${INTUIZI_BIN:-./bin/intuizi}
WAIT_TIMEOUT=${LIVE_WAIT_TIMEOUT:-20m}

[ -x "$B" ] || { echo "no binary at $B (set INTUIZI_BIN or run make build)" >&2; exit 2; }
command -v jq >/dev/null || { echo "jq is required" >&2; exit 2; }

mkdir -p "$OUT"; R="$OUT/results.md"; : > "$R"
# The script's own stdout and stderr, for the traps below: a signal can land
# while this shell's output is redirected, as it is while record() writes, and
# the rest of the run, cleanup included, would then print there.
exec 3>&1 4>&2
pass=0; fail=0; n=0
declare -a PROJECTS=() AUDIENCES=() COHORTS=() SCHEDULES=() SUBMISSIONS=() INFLIGHT=()

I() { "$B" --base-url "$BASE" "$@"; }

# step <expected-exit|any> <label> <cmd...>; stdout lands in $OUT/<n>.out.
# INFLIGHT holds the step while it runs, for interrupted() below.
step() {
  local want=$1 label=$2; shift 2; n=$((n+1))
  INFLIGHT=("$want" "$label" "$@")
  # In a subshell, because the command is often the function I, and a function
  # takes its redirections in this shell: a Ctrl-C inside it would leave this
  # shell printing to the step's files. The subshell closes 3 and 4, so a
  # command left running after the script is killed does not hold them.
  ( exec 3>&- 4>&-; "$@" ) >"$OUT/$n.out" 2>"$OUT/$n.err"; local got=$?
  INFLIGHT=()
  local mark=PASS; [ "$want" = any ] || [ "$got" = "$want" ] || mark=FAIL
  record $mark "$got" "$want" "$label" "$@"
}

# record <PASS|FAIL> <exit> <expected-exit|any> <label> <cmd...>: logs step $n.
record() {
  local mark=$1 got=$2 want=$3 label=$4; shift 4
  local so="$OUT/$n.out" se="$OUT/$n.err"
  [ $mark = PASS ] && pass=$((pass+1)) || fail=$((fail+1))
  {
    echo "### $n. $label  [$mark] exit=$got want=$want"
    echo '```'; printf '%q ' "$@"; echo; echo '```'
    [ -s "$so" ] && { echo "stdout:"; echo '```'; head -c 1500 "$so" | head -25; echo '```'; }
    [ -s "$se" ] && { echo "stderr:"; echo '```'; head -c 800 "$se" | head -12; echo '```'; }
    echo
  } >> "$R"
  echo "$mark [$got] $label"
  LAST_OUT=$so; LAST_EXIT=$got
}
first() { head -1 "$LAST_OUT"; }

# The INT trap. It runs once the command in flight returns, before step() can
# log it, so it logs that step here, as failed, and then ends the run.
interrupted() {
  local got=$?  # first, before anything resets $?
  exec >&3 2>&4
  if [ "${#INFLIGHT[@]}" -gt 0 ]; then
    record FAIL "$got" "${INFLIGHT[0]}" "${INFLIGHT[1]} (interrupted by Ctrl-C)" "${INFLIGHT[@]:2}"
    INFLIGHT=()  # logged; cleanup() must not log it again
  fi
  exit 130
}

cleanup() {
  local rc=$? id  # first, before anything resets $?
  exec >&3 2>&4
  # A step still in flight here was cut short by a signal with no trap, such as
  # SIGTERM: bash runs this trap at once, without waiting for the step's
  # command, so its exit status is unknown. Log it as failed, so the Summary
  # does not read 0 failed for a killed run.
  if [ "${#INFLIGHT[@]}" -gt 0 ]; then
    record FAIL "?" "${INFLIGHT[0]}" "${INFLIGHT[1]} (cut short by a signal)" "${INFLIGHT[@]:2}"
    INFLIGHT=()
  fi
  # Unless a Ctrl-C stopped the run, the first one here costs only the delete
  # in flight, which fails like any other step; the next one ends cleanup.
  [ "$rc" -eq 130 ] || trap 'trap interrupted INT' INT
  for id in "${SUBMISSIONS[@]}"; do step 0 "cleanup poi submissions delete $id" I poi submissions delete "$id" --yes; done
  for id in "${SCHEDULES[@]}";   do step 0 "cleanup schedules delete $id"       I schedules delete "$id" --yes; done
  for id in "${COHORTS[@]}";     do step 0 "cleanup cohorts delete $id"         I cohorts delete "$id" --yes; done
  for id in "${AUDIENCES[@]}";   do step 0 "cleanup audiences delete $id"       I audiences delete "$id" --yes; done
  for id in "${PROJECTS[@]}";    do step 0 "cleanup projects delete $id"        I projects delete "$id" --yes; done
  { echo; echo "## Summary: $pass passed, $fail failed, $n steps"; } >> "$R"
  echo "== $pass passed, $fail failed, $n steps; report: $R"
  # Bash discards an EXIT trap's return status, so a failed step has to turn a
  # clean exit into exit 1 here. Any other exit keeps its own status: 2 from a
  # setup check, 130 from the INT trap below. SIGTERM runs this trap with $?
  # still 0, but bash then dies of the signal (143) whatever the trap does.
  if [ "$rc" -eq 0 ] && [ "$fail" -gt 0 ]; then exit 1; fi
}
trap cleanup EXIT
# The CLI catches Ctrl-C and exits 130 rather than dying of the signal, and bash
# then goes on to the next step as if the command had just failed. Exiting here
# ends the run instead, once the step in flight returns, and the EXIT trap
# cleans up. After a Ctrl-C this trap stays set, so a second one ends cleanup;
# when the run ended some other way, cleanup() first sets a one-shot trap.
trap interrupted INT

echo "# Live test: $BASE, $(date -u +%FT%TZ), binary $($B version)" >> "$R"; echo >> "$R"

# ------------------------------------------------------------------ auth
step 0 "auth status --verify" I auth status --verify

# ------------------------------------------------------------------ reads
for c in "audiences list" "audiences list --per-page 3" "activations list" "cohorts list" "schedules list" \
         "projects list" "webhooks list" "usage" "poi segments list" "poi categories list" "poi brands list" \
         "poi locations list --per-page 5" "poi submissions list"; do
  # shellcheck disable=SC2086
  step 0 "$c" I $c
  # shellcheck disable=SC2086
  step 0 "$c --json" I $c --json
done
step 0 "audiences list --quiet" I audiences list --quiet
step 0 "usage --month" I usage --month "$(date -u +%Y-%m)"

# Ids the catalogs below need, read from this console rather than assumed.
step 0 "reference poi brands --search starbucks --quiet" I reference poi brands --search starbucks --quiet
SBUX=$(first); SBUX=${SBUX:-1}
step 0 "reference common endpoint-partners --quiet" I reference common endpoint-partners --quiet
PARTNER=$(first); PARTNER=${PARTNER:-1}

# Every reference catalog, --json and --quiet. Lines are eval'd so quoted
# values survive. recency-limits and skus coverage refuse --quiet by design
# (rows have no id), and so does skus insights with --dimension total (its one
# row is the total); skus insights by brand prints its values.
while IFS= read -r line; do
  [ -z "$line" ] && continue
  eval "set -- $line"
  step 0 "reference $*  --json" I reference "$@" --json
  want=0; case "$*" in "profile-attributes recency-limits"|"skus coverage"|"skus insights --dimension total") want=2;; esac
  step $want "reference $*  --quiet" I reference "$@" --quiet
done <<CATS
common dataset-types
common countries
common states --countries USA
common cities --states CA
common dmas --countries USA
common zipcodes --cities "San Francisco"
common operators
common languages
common signal-providers --data-type POI
common endpoint-partners
common endpoint-connections
common pricing-models --partner-id $PARTNER
common datastreams --partner-id $PARTNER
common datastream-visualizations
common datastream-visualizations --dataset-type POI
common schedule-frequencies
common schedule-windows
common schedule-endings
poi segments
poi categories
poi brands --search starbucks
poi locations --brands $SBUX --per-page 5
apps categories
apps tags
apps os
apps bundle-ids --per-page 5
apps taxonomies
web iab-categories
web iab-subcategories
web domains --search google --per-page 5
web ref-domains --search google --per-page 5
web browsers
web device-types
web device-makes
web device-oses
ctv vendors
ctv content-types
ctv content-genres
ctv channel-names --search cnn
ctv device-types
ctv device-makes
ctv device-oses
ctv connection-types
ctv isps --per-page 5
ctv series --per-page 5
transactions categories
transactions subcategories
transactions brands --per-page 5
transactions incomes
transactions ages
transactions genders
transactions ethnicities
demographics genders
demographics ages
demographics marital-statuses
demographics incomes
profile-attributes categories
profile-attributes keys
profile-attributes values --per-page 5
profile-attributes recency-limits
deidentified fields
skus merchants
skus brands --search dove --per-page 5
skus categories
skus categories --search food
skus device-values --field os
skus coverage
skus insights --dimension total
skus insights --dimension brand --limit 5
audio feeds
audio apps --per-page 5
audio series --per-page 5
audio device-values --field os
cohorts list
CATS

# ------------------------------------------------------------------ error paths
step 1 "404 -> exit 1" I audiences show 999999999
step 1 "404 --json prints the envelope, exit 1" I audiences show 999999999 --json
step 1 "bad token -> 401 exit 1" env INTUIZI_API_TOKEN=not-a-real-token "$B" --base-url "$BASE" audiences list
step 2 "unknown flag -> exit 2" I audiences list --nope
step 2 "unknown subcommand -> exit 2" I reference common state
step 2 "missing required flag -> exit 2" I reference common states
step 2 "activations preview without a range -> exit 2" I activations preview --audience-id 1
step 2 "activations preview upside-down range -> exit 2" I activations preview --audience-id 1 --freq-min 5 --freq-max 2
step 2 "activations preview --quiet -> exit 2" I activations preview --audience-id 1 --freq-min 1 --freq-max 2 --quiet

# ------------------------------------------------------------------ create / delete
STAMP=$(date -u +%Y%m%d-%H%M%S)
step 0 "projects create" I projects create --name "cli-live-test $STAMP" --quiet
PROJECT=$(first); [ -n "$PROJECT" ] && PROJECTS+=("$PROJECT")
step 0 "projects show" I projects show "$PROJECT"

# One brand, one city, one day: a small scan.
START=$(date -u -v-10d +%F 2>/dev/null || date -u -d '10 days ago' +%F)
END=$(date -u -v-9d +%F 2>/dev/null || date -u -d '9 days ago' +%F)
SCHED_START=$(date -u -v+2d '+%F 06:00:00' 2>/dev/null || date -u -d '+2 days' '+%F 06:00:00')
[ -n "$START" ] && [ -n "$END" ] && [ -n "$SCHED_START" ] || { echo "date arithmetic failed" >&2; exit 2; }
AUDFLAGS=(--type poi --brand "$SBUX" --country USA --state CA --city "San Francisco" --start-date "$START" --end-date "$END")
step 0 "audiences create --dry-run" I audiences create "${AUDFLAGS[@]}" --name "cli-live-test $STAMP" --dry-run
step 0 "audiences create --wait --quiet" I audiences create "${AUDFLAGS[@]}" --name "cli-live-test $STAMP" --wait --timeout "$WAIT_TIMEOUT" --quiet
AUD=$(first); [ -n "$AUD" ] && AUDIENCES+=("$AUD")
step 0 "audiences show" I audiences show "$AUD"
step 0 "audiences show --json" I audiences show "$AUD" --json
step 0 "audiences create --file - (body from --dry-run)" bash -c "'$B' --base-url '$BASE' audiences create --type poi --brand $SBUX --country USA --start-date $START --end-date $END --name 'cli-live-test file $STAMP' --dry-run | '$B' --base-url '$BASE' audiences create --file - --quiet"
AUD2=$(first); [ -n "$AUD2" ] && AUDIENCES+=("$AUD2")
# An estimate of the audience just built: the same flags, so the same recipe.
# It carries an Idempotency-Key, so the same body sent again with the same key
# replays it rather than scanning twice.
EKEY="cli-live-$STAMP-$$"
step 0 "audiences estimate create --dry-run" I audiences estimate create "${AUDFLAGS[@]}" --name "cli-live-test $STAMP" --dry-run
step 0 "audiences estimate create --wait --quiet" I audiences estimate create "${AUDFLAGS[@]}" --name "cli-live-test $STAMP" --idempotency-key "$EKEY" --wait --timeout "$WAIT_TIMEOUT" --quiet
EST=$(first)
step 0 "audiences estimate create with the same key replays the estimate" bash -c "again=\$('$B' --base-url '$BASE' audiences estimate create --type poi --brand '$SBUX' --country USA --state CA --city 'San Francisco' --start-date '$START' --end-date '$END' --name 'cli-live-test $STAMP' --idempotency-key '$EKEY' --quiet); echo \"first $EST again \$again\"; [ -n '$EST' ] && [ \"\$again\" = '$EST' ]"
step 0 "audiences estimate show" I audiences estimate show "$EST"
step 0 "audiences estimate show --wait --json" I audiences estimate show "$EST" --wait --json
step 0 "estimate and audience share a recipe_hash" bash -c "a=\$('$B' --base-url '$BASE' audiences show '$AUD' --json | jq -r '.data[0].recipe_hash'); e=\$('$B' --base-url '$BASE' audiences estimate show '$EST' --json | jq -r '.data[0].recipe_hash'); echo \"audience \$a estimate \$e\"; [ -n \"\$a\" ] && [ \"\$a\" != null ] && [ \"\$a\" = \"\$e\" ]"

step any "audiences lookalike create --notify=false --dry-run (capability may be off)" I audiences lookalike create --name "cli-live-lal $STAMP" --source-audience-id "$AUD" --target-size 10000 --signal poi --country USA --notify=false --dry-run

# Origin: a --dry-run only, and only where this console lists Origin providers;
# without them the CLI has no default to fill signal_providers with.
step any "reference common signal-providers --data-type Origin --quiet" I reference common signal-providers --data-type Origin --quiet
if [ -n "$(first)" ]; then
  step 0 "audiences create --type origin --dry-run" I audiences create --type origin --country USA --start-date "$START" --end-date "$END" --name "cli-live-origin $STAMP" --dry-run
fi
step 2 "audiences create --type origin --brand is refused" I audiences create --type origin --country USA --brand "$SBUX" --start-date "$START" --end-date "$END" --name "cli-live-origin $STAMP" --dry-run

# SKUs: a --dry-run only, and only where this account has the dataset; without
# it every SKUs catalog reads empty and there is no brand key to build from.
step 0 "reference skus brands --per-page 1 --quiet" I reference skus brands --per-page 1 --quiet
SKUBRAND=$(first)
if [ -n "$SKUBRAND" ]; then
  step 0 "audiences create --type skus --dry-run" I audiences create --type skus --brand "$SKUBRAND" --country USA --start-date "$START" --end-date "$END" --name "cli-live-skus $STAMP" --dry-run
  step 0 "audiences estimate create --type skus --dry-run" I audiences estimate create --type skus --brand "$SKUBRAND" --match-strictness 3 --start-date "$START" --end-date "$END" --name "cli-live-skus $STAMP" --dry-run
  # A category id and an OS value read from this console; a value such as
  # MAC OS holds a space, so it stays quoted.
  step 0 "reference skus categories --quiet" I reference skus categories --quiet
  SKUCAT=$(first)
  step 0 "reference skus device-values --field os --quiet" I reference skus device-values --field os --quiet
  SKUOS=$(first)
  if [ -n "$SKUCAT" ] && [ -n "$SKUOS" ]; then
    step 0 "audiences create --type skus --category --device-os --dry-run" I audiences create --type skus --category "$SKUCAT" --device-os "$SKUOS" --start-date "$START" --end-date "$END" --name "cli-live-skus $STAMP" --dry-run
  fi
  step 0 "audiences create --type skus --top-spenders 10 --dry-run" I audiences create --type skus --brand "$SKUBRAND" --top-spenders 10 --start-date "$START" --end-date "$END" --name "cli-live-skus $STAMP" --dry-run
  step 2 "audiences create --type skus --top-spenders 7 is refused" I audiences create --type skus --brand "$SKUBRAND" --top-spenders 7 --start-date "$START" --end-date "$END" --name "cli-live-skus $STAMP" --dry-run
fi
step 2 "audiences create --type skus --device-os \"\" is refused" I audiences create --type skus --brand dove --device-os "" --start-date "$START" --end-date "$END" --name "cli-live-skus $STAMP" --dry-run
step 2 "audiences create --type skus --provider is refused" I audiences create --type skus --brand dove --provider x --start-date "$START" --end-date "$END" --name "cli-live-skus $STAMP" --dry-run

# Audio: a --dry-run only, and only where this account has the dataset and an
# Audio signal provider (an admin adds the provider by hand). Without them the
# catalogs read empty and the provider read fails.
step 0 "reference audio apps --per-page 1 --quiet" I reference audio apps --per-page 1 --quiet
AUDAPP=$(first)
step any "reference common signal-providers --data-type Audio --quiet" I reference common signal-providers --data-type Audio --quiet
AUDPROV=$(first)
if [ -n "$AUDAPP" ] && [ -n "$AUDPROV" ]; then
  step 0 "audiences create --type audio --dry-run" I audiences create --type audio --app "$AUDAPP" --audio-feed 3 --country USA --start-date "$START" --end-date "$END" --name "cli-live-audio $STAMP" --dry-run
  step 0 "audiences estimate create --type audio --dry-run" I audiences estimate create --type audio --audio-feed 3 --country USA --start-date "$START" --end-date "$END" --name "cli-live-audio $STAMP" --dry-run
fi
step 2 "audiences create --type audio --city is refused" I audiences create --type audio --city Austin --start-date "$START" --end-date "$END" --name "cli-live-audio $STAMP" --dry-run
step 2 "audiences create --type audio --audio-feed 2 is refused" I audiences create --type audio --audio-feed 2 --start-date "$START" --end-date "$END" --name "cli-live-audio $STAMP" --dry-run

step 0 "cohorts create --audience-id" I cohorts create --audience-id "$AUD" --device-limit 100 --quiet
COH=$(first); [ -n "$COH" ] && COHORTS+=("$COH")
step 0 "cohorts show" I cohorts show "$COH"

CSV="$OUT/members.csv"
printf 'email_sha256,tier\n%s,gold\n%s,silver\n' "$(printf a@example.com | sha256sum | cut -d' ' -f1)" "$(printf b@example.com | sha256sum | cut -d' ' -f1)" > "$CSV"
step 0 "uploads reserve" I uploads reserve --purpose cohort --filename members.csv --content-length "$(wc -c < "$CSV" | tr -d ' ')" --json
step 0 "uploads put" I uploads put "$CSV" --purpose cohort
REF=$(first)
step 0 "cohorts preview --upload-reference" I cohorts preview --upload-reference "$REF"
step 0 "cohorts preview --json" I cohorts preview --upload-reference "$REF" --json
step 0 "cohorts create --upload-reference" I cohorts create --name "cli-live-upload $STAMP" --upload-reference "$REF" --file-format csv --identifier-type hem_sha256 --identifier-column email_sha256 --metadata-columns tier --quiet
COH2=$(first); [ -n "$COH2" ] && COHORTS+=("$COH2")

step 0 "schedules create --dry-run" I schedules create --name "cli-live-sched $STAMP" --audience-id "$AUD" --start "$SCHED_START" --timezone America/New_York --frequency weekly --window 2 --project-id "$PROJECT" --dry-run
step 0 "schedules create" I schedules create --name "cli-live-sched $STAMP" --audience-id "$AUD" --start "$SCHED_START" --timezone America/New_York --frequency weekly --window 2 --project-id "$PROJECT" --quiet
SCH=$(first); [ -n "$SCH" ] && SCHEDULES+=("$SCH")
step 0 "schedules show" I schedules show "$SCH"
step 0 "schedules deactivate" I schedules deactivate "$SCH"
step 0 "schedules activate" I schedules activate "$SCH"

# Activations: --dry-run only, with ids that exist on this console.
step 0 "reference common endpoint-connections --quiet" I reference common endpoint-connections --quiet
EC=$(first)
step 0 "reference common pricing-models --quiet" I reference common pricing-models --partner-id "$PARTNER" --quiet
PM=$(first)
step 0 "reference common datastreams --quiet" I reference common datastreams --partner-id "$PARTNER" --quiet
DS=$(first)

# The frequency analysis is a gated feature (403 when it is off), so the
# preview steps run only where the build succeeds. The whole range sums to
# histogram_total. An audience with no devices has no histogram to preview,
# but its 422 still shows the analysis was recorded: one built without it
# names that instead.
FREQ_START=${LIVE_FREQ_START:-$START}; FREQ_END=${LIVE_FREQ_END:-$END}; FREQ_BRAND=${LIVE_FREQ_BRAND:-$SBUX}
step any "audiences create --frequency --wait --quiet (capability may be off)" I audiences create --type poi --brand "$FREQ_BRAND" --country USA --state CA --start-date "$FREQ_START" --end-date "$FREQ_END" --name "cli-live-freq $STAMP" --frequency --wait --timeout "$WAIT_TIMEOUT" --quiet
FREQ_OK=$LAST_EXIT; AUD3=$(first); [ -n "$AUD3" ] && AUDIENCES+=("$AUD3")
FREQ_COUNT=0
if [ "$FREQ_OK" = 0 ] && [ -n "$AUD3" ]; then
  FREQ_COUNT=$(I audiences show "$AUD3" --json | jq -r '.data[0].results_count // 0')
fi
if [ "$FREQ_OK" = 0 ] && [ -n "$AUD3" ] && [ "${FREQ_COUNT:-0}" = 0 ]; then
  step 0 "activations preview of an empty --frequency audience names the missing histogram" bash -c "err=\$('$B' --base-url '$BASE' activations preview --audience-id '$AUD3' --freq-min 1 --freq-max 1 2>&1 >/dev/null); rc=\$?; echo \"\$err\"; [ \$rc = 1 ] && grep -q 'no frequency distribution' <<<\"\$err\""
elif [ "$FREQ_OK" = 0 ] && [ -n "$AUD3" ]; then
  step 0 "activations preview" I activations preview --audience-id "$AUD3" --freq-min 1 --freq-max 1
  step 0 "activations preview --json" I activations preview --audience-id "$AUD3" --freq-min 1 --freq-max 1 --json
  FMIN=$(jq -r '.data[0].frequency_bounds.min // empty' "$LAST_OUT"); FMAX=$(jq -r '.data[0].frequency_bounds.max // empty' "$LAST_OUT")
  if [ -n "$FMIN" ] && [ -n "$FMAX" ]; then
    step 0 "activations preview over the whole range sums the histogram" bash -c "'$B' --base-url '$BASE' activations preview --audience-id '$AUD3' --freq-min '$FMIN' --freq-max '$FMAX' --json | jq -e '.data[0] | .filtered_count == .histogram_total'"
    step 1 "activations preview past the upper bound -> 422, exit 1" I activations preview --audience-id "$AUD3" --freq-min "$FMIN" --freq-max "$((FMAX + 1))"
    HASH=$(I activations preview --audience-id "$AUD3" --freq-min "$FMIN" --freq-max "$FMAX" --json | jq -r '.data[0].filter_hash // empty')
    if [ -n "$EC" ] && [ -n "$PM" ] && [ -n "$HASH" ]; then
      # shellcheck disable=SC2086
      step 0 "activations create --freq-min --freq-max --filter-hash --dry-run (never sent)" I activations create --audience-id "$AUD3" --endpoint-connection-id "$EC" --pricing-model-id "$PM" ${DS:+--datastream $DS} --freq-min "$FMIN" --freq-max "$FMAX" --filter-hash "$HASH" --dry-run
    fi
  fi
fi
step 0 "activations preview of an audience without a frequency analysis -> 422 naming it" bash -c "err=\$('$B' --base-url '$BASE' activations preview --audience-id '$AUD2' --freq-min 1 --freq-max 1 2>&1 >/dev/null); rc=\$?; echo \"\$err\"; [ \$rc = 1 ] && grep -q 'without a frequency analysis' <<<\"\$err\""

if [ -n "$EC" ] && [ -n "$PM" ]; then
  # Without --datastream the body is valid but would deliver nothing, which
  # stderr says; pipefail keeps the CLI's own exit code in the result.
  step 0 "activations create --dry-run without --datastream warns" bash -c "set -o pipefail; '$B' --base-url '$BASE' activations create --audience-id '$AUD' --endpoint-connection-id '$EC' --pricing-model-id '$PM' --project-id '$PROJECT' --dry-run 2>&1 >/dev/null | grep 'deliver nothing'"
  if [ -n "$DS" ]; then
    step 0 "activations create --datastream --dry-run (never sent)" I activations create --audience-id "$AUD" --endpoint-connection-id "$EC" --pricing-model-id "$PM" --datastream "$DS" --project-id "$PROJECT" --dry-run
  fi
  # shellcheck disable=SC2086
  step 2 "activations create --dry-run --wait is refused" I activations create --audience-id "$AUD" --endpoint-connection-id "$EC" --pricing-model-id "$PM" ${DS:+--datastream $DS} --dry-run --wait
fi

# POI submissions against the first first-party brand, by file and by upload.
step 0 "poi brands list --quiet" I poi brands list --quiet
BRAND=$(first)
if [ -n "$BRAND" ]; then
  LOC="$OUT/locations.csv"
  printf 'name,latitude,longitude,country|alpha_3\ncli-live-test %s,37.7749,-122.4194,USA\n' "$STAMP" > "$LOC"
  step 0 "poi submissions create --file" I poi submissions create --name "cli-live-poi $STAMP" --brand-id "$BRAND" --file "$LOC" --quiet
  SUB=$(first); [ -n "$SUB" ] && SUBMISSIONS+=("$SUB")
  step 0 "poi submissions show" I poi submissions show "$SUB"
  step 0 "uploads put --purpose poi_submission" I uploads put "$LOC" --purpose poi_submission
  PREF=$(first)
  step 0 "poi submissions create --upload-reference" I poi submissions create --name "cli-live-poi-upl $STAMP" --brand-id "$BRAND" --upload-reference "$PREF" --quiet
  SUB2=$(first); [ -n "$SUB2" ] && SUBMISSIONS+=("$SUB2")
  # The console can answer 422 for a few seconds after an upload-created
  # submission appears; give it a moment before the cleanup deletes it.
  sleep 10
fi
