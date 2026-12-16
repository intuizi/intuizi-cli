package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// referenceEndpoints returns every row of the table, keyed group/item.
func referenceEndpoints(t *testing.T) map[string]endpoint {
	t.Helper()

	all := make(map[string]endpoint)
	for _, g := range referenceGroups {
		for _, e := range g.endpoints {
			key := g.name + "/" + e.item
			if _, dup := all[key]; dup {
				t.Fatalf("duplicate command %q", key)
			}
			all[key] = e
		}
	}
	return all
}

// wantPaths is every documented reference endpoint. A row added or dropped
// without updating this list fails the coverage test below.
var wantPaths = []string{
	"/analyses/reference/affinity-transactions/ages",
	"/analyses/reference/affinity-transactions/brands",
	"/analyses/reference/affinity-transactions/categories",
	"/analyses/reference/affinity-transactions/ethnicities",
	"/analyses/reference/affinity-transactions/genders",
	"/analyses/reference/affinity-transactions/incomes",
	"/analyses/reference/affinity-transactions/subcategories",
	"/analyses/reference/apps/bundle-ids",
	"/analyses/reference/apps/categories",
	"/analyses/reference/apps/os",
	"/analyses/reference/apps/tags",
	"/analyses/reference/apps/taxonomies",
	"/analyses/reference/audio/apps",
	"/analyses/reference/audio/device-values",
	"/analyses/reference/audio/feeds",
	"/analyses/reference/audio/series",
	"/analyses/reference/cohorts/get-cohorts",
	"/analyses/reference/connectivity/networks",
	"/analyses/reference/common/cities",
	"/analyses/reference/common/countries",
	"/analyses/reference/common/dataset-types",
	"/analyses/reference/common/datastream-visualizations",
	"/analyses/reference/common/datastreams",
	"/analyses/reference/common/dmas",
	"/analyses/reference/common/endpoint-connections",
	"/analyses/reference/common/endpoint-partners",
	"/analyses/reference/common/languages",
	"/analyses/reference/common/operators",
	"/analyses/reference/common/pricing-models",
	"/analyses/reference/common/schedule-endings",
	"/analyses/reference/common/schedule-frequencies",
	"/analyses/reference/common/schedule-windows",
	"/analyses/reference/common/signal-providers",
	"/analyses/reference/common/states",
	"/analyses/reference/common/zipcodes",
	"/analyses/reference/ctv/channel-names",
	"/analyses/reference/ctv/connection-types",
	"/analyses/reference/ctv/content-genres",
	"/analyses/reference/ctv/content-types",
	"/analyses/reference/ctv/device-makes",
	"/analyses/reference/ctv/device-oses",
	"/analyses/reference/ctv/device-types",
	"/analyses/reference/ctv/isps",
	"/analyses/reference/ctv/series",
	"/analyses/reference/ctv/vendors",
	"/analyses/reference/deidentified/fields",
	"/analyses/reference/demographics/ages",
	"/analyses/reference/demographics/genders",
	"/analyses/reference/demographics/incomes",
	"/analyses/reference/demographics/marital-statuses",
	"/analyses/reference/poi/brands",
	"/analyses/reference/poi/categories",
	"/analyses/reference/poi/locations",
	"/analyses/reference/poi/segments",
	"/analyses/reference/profile-attributes/categories",
	"/analyses/reference/profile-attributes/keys",
	"/analyses/reference/profile-attributes/recency-limits",
	"/analyses/reference/profile-attributes/values",
	"/analyses/reference/skus/brands",
	"/analyses/reference/skus/categories",
	"/analyses/reference/skus/coverage",
	"/analyses/reference/skus/device-values",
	"/analyses/reference/skus/insights",
	"/analyses/reference/skus/merchants",
	"/analyses/reference/web/browsers",
	"/analyses/reference/web/device-makes",
	"/analyses/reference/web/device-oses",
	"/analyses/reference/web/device-types",
	"/analyses/reference/web/domains",
	"/analyses/reference/web/iab-categories",
	"/analyses/reference/web/iab-subcategories",
	"/analyses/reference/web/ref-domains",
}

func TestReferenceCoversEveryDocumentedPath(t *testing.T) {
	built := make(map[string]bool)
	for _, g := range referenceGroups {
		group := g.path
		if group == "" {
			group = g.name
		}
		for _, e := range g.endpoints {
			segment := e.path
			if segment == "" {
				segment = e.item
			}
			built[referencePrefix+group+"/"+segment] = true
		}
	}

	for _, want := range wantPaths {
		if !built[want] {
			t.Errorf("no command builds %s", want)
		}
		delete(built, want)
	}
	for extra := range built {
		t.Errorf("command builds %s, which is not in wantPaths", extra)
	}
	if len(wantPaths) != 72 {
		t.Errorf("wantPaths has %d entries, want 72", len(wantPaths))
	}
}

func TestReferenceTableIsWellFormed(t *testing.T) {
	for key, e := range referenceEndpoints(t) {
		if e.short == "" {
			t.Errorf("%s: empty Short, so it is invisible in --help", key)
		}
		if e.noSearch && e.paged {
			t.Errorf("%s: noSearch drops --search, and a paged read is searched", key)
		}
		// A read with no search takes no parameters, unless the row says
		// outright that it does.
		if e.noSearch && len(e.params) > 0 && !e.paramsWithoutSearch {
			t.Errorf("%s: noSearch with params must set paramsWithoutSearch on purpose", key)
		}
		if e.paramsWithoutSearch && (!e.noSearch || len(e.params) == 0) {
			t.Errorf("%s: paramsWithoutSearch needs noSearch and at least one param", key)
		}
		seen := make(map[string]bool)
		seenFlags := make(map[string]bool)
		for _, p := range e.params {
			if p.name == "" {
				t.Errorf("%s: param with no name", key)
			}
			if seen[p.name] {
				t.Errorf("%s: duplicate param %q", key, p.name)
			}
			seen[p.name] = true

			// Two params that collide on flag name panic pflag, and every
			// command is built in init(), so the whole binary would die at
			// startup - not just this one command.
			if flag := flagName(p.name); seenFlags[flag] {
				t.Errorf("%s: param %q collides on flag name --%s", key, p.name, flag)
			} else {
				seenFlags[flag] = true
			}
			if p.help == "" {
				t.Errorf("%s: param %q has no help text", key, p.name)
			}
			// These come from the paged/noSearch fields; listing them as params
			// would register the flag twice and panic.
			switch p.name {
			case "search", "page", "per_page":
				t.Errorf("%s: %q is added automatically, drop it from params", key, p.name)
			}
		}
	}
}

// TestReferenceNoSearchRowsArePinned lists the reads that drop --search by
// name: marking a searchable catalog noSearch by mistake would remove its
// flag without any other test failing.
func TestReferenceNoSearchRowsArePinned(t *testing.T) {
	want := map[string]bool{
		"profile-attributes/recency-limits": true,
		"skus/coverage":                     true,
		"skus/insights":                     true,
	}
	for key, e := range referenceEndpoints(t) {
		if e.noSearch != want[key] {
			t.Errorf("%s: noSearch = %v, want %v", key, e.noSearch, want[key])
		}
	}
}

// TestReferenceRequiredParams pins the reads with required parameters.
func TestReferenceRequiredParams(t *testing.T) {
	want := map[string][]string{
		"common/states":           {"countries"},
		"common/cities":           {"states"},
		"common/dmas":             {"countries"},
		"common/zipcodes":         {"cities"},
		"common/signal-providers": {"dataType"},
		"common/pricing-models":   {"partner_id"},
		"common/datastreams":      {"partner_id"},
		"skus/device-values":      {"field"},
		"audio/device-values":     {"field"},
		"skus/insights":           {"dimension"},
	}

	for key, e := range referenceEndpoints(t) {
		var got []string
		for _, p := range e.params {
			if p.required {
				got = append(got, p.name)
			}
		}
		if strings.Join(got, ",") != strings.Join(want[key], ",") {
			t.Errorf("%s: required params are %v, want %v", key, got, want[key])
		}
	}
}

func TestFlagName(t *testing.T) {
	cases := map[string]string{
		"countries":         "countries",
		"category_ids":      "category-ids",
		"datasetType":       "dataset-type",
		"dataType":          "data-type",
		"partner_id":        "partner-id",
		"subcategory_codes": "subcategory-codes",
	}
	for in, want := range cases {
		if got := flagName(in); got != want {
			t.Errorf("flagName(%q) = %q, want %q", in, got, want)
		}
	}
}

// serve stands in for the API, recording each request's query.
func serve(t *testing.T, body string) (*httptest.Server, *[]string) {
	t.Helper()

	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)

	return srv, &queries
}

// runCmd executes one endpoint's command against a fake server. Commands are
// built fresh per call: a reused cobra command reports old flags as Changed.
func runCmd(t *testing.T, group string, e endpoint, baseURL string, args ...string) string {
	t.Helper()

	t.Setenv("INTUIZI_API_TOKEN", "test-token")
	previous := baseURLFlag
	baseURLFlag = baseURL
	t.Cleanup(func() { baseURLFlag = previous })

	cmd := e.command(group)
	var stdout, stderr strings.Builder
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SetArgs(args)
	cmd.SetContext(context.Background())

	if err := cmd.Execute(); err != nil {
		t.Fatalf("%s %s: %v (stderr: %s)", group, e.item, err, stderr.String())
	}
	return stdout.String()
}

const flatBody = `{"status":"success","code":200,"message":"ok","data":[{"value":"US","text":"United States (US)"}]}`

func TestQueryBuilding(t *testing.T) {
	tests := []struct {
		name  string
		group string
		item  string
		args  []string
		want  string
	}{
		{
			name:  "no flags sends no query at all",
			group: "common", item: "countries",
			want: "",
		},
		{
			name:  "scalar param keeps the API's own spelling",
			group: "common", item: "countries",
			args: []string{"--dataset-type", "WebDomain"},
			want: "datasetType=WebDomain",
		},
		{
			name:  "datastream-visualizations narrows by the API's dataset_type",
			group: "common", item: "datastream-visualizations",
			args: []string{"--dataset-type", "POI"},
			want: "dataset_type=POI",
		},
		{
			name:  "string slices repeat under a bracketed key",
			group: "common", item: "states",
			args: []string{"--countries", "US", "--countries", "CA"},
			want: "countries%5B%5D=US&countries%5B%5D=CA",
		},
		{
			name:  "a value containing a comma is one value, not two",
			group: "common", item: "cities",
			args: []string{"--states", "NY", "--search", "Springfield, IL"},
			want: "search=Springfield%2C+IL&states%5B%5D=NY",
		},
		{
			name:  "int slices accept a comma-separated list",
			group: "poi", item: "categories",
			args: []string{"--segments", "1,2"},
			want: "segments%5B%5D=1&segments%5B%5D=2",
		},
		{
			name:  "pagination flags use the API's snake_case",
			group: "apps", item: "categories",
			args: []string{"--page", "2", "--per-page", "50"},
			want: "page=2&per_page=50",
		},
		{
			name:  "an empty --search is still sent, because the user asked for it",
			group: "ctv", item: "vendors",
			args: []string{"--search", ""},
			want: "search=",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv, queries := serve(t, flatBody)
			e := findEndpoint(t, tc.group, tc.item)
			runCmd(t, tc.group, e, srv.URL, tc.args...)

			if len(*queries) != 1 {
				t.Fatalf("got %d requests, want 1", len(*queries))
			}
			if (*queries)[0] != tc.want {
				t.Errorf("query = %q, want %q", (*queries)[0], tc.want)
			}
		})
	}
}

func TestUnsetPaginationFlagsAreNotSent(t *testing.T) {
	srv, queries := serve(t, flatBody)
	e := findEndpoint(t, "apps", "categories")
	runCmd(t, "apps", e, srv.URL)

	// per_page=0 is a validation error, so an untouched flag must stay off the wire.
	if (*queries)[0] != "" {
		t.Errorf("query = %q, want empty", (*queries)[0])
	}
}

func TestMissingRequiredFlagIsAUsageError(t *testing.T) {
	t.Setenv("INTUIZI_API_TOKEN", "test-token")

	cmd := findEndpoint(t, "common", "states").command("common")
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs(nil)
	cmd.SetContext(context.Background())

	err := cmd.Execute()
	if err == nil {
		t.Fatal("expected an error when --countries is missing")
	}
	if !strings.Contains(err.Error(), "countries") {
		t.Errorf("error should name the missing flag, got %v", err)
	}
}

func TestJSONPrintsTheEnvelopeNotJustData(t *testing.T) {
	srv, _ := serve(t, flatBody)

	jsonOutput = true
	t.Cleanup(func() { jsonOutput = false })

	out := runCmd(t, "common", findEndpoint(t, "common", "countries"), srv.URL)

	for _, key := range []string{`"status"`, `"code"`, `"message"`, `"data"`} {
		if !strings.Contains(out, key) {
			t.Errorf("output is missing %s:\n%s", key, out)
		}
	}
}

func TestCohortsListUsesTheGetCohortsSegment(t *testing.T) {
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, flatBody)
	}))
	t.Cleanup(srv.Close)

	runCmd(t, "cohorts", findEndpoint(t, "cohorts", "list"), srv.URL)

	if want := "/api/v2/analyses/reference/cohorts/get-cohorts"; path != want {
		t.Errorf("path = %q, want %q", path, want)
	}
}

func findEndpoint(t *testing.T, group, item string) endpoint {
	t.Helper()

	for _, g := range referenceGroups {
		if g.name != group {
			continue
		}
		for _, e := range g.endpoints {
			if e.item == item {
				return e
			}
		}
	}
	t.Fatalf("no endpoint %s/%s in the table", group, item)
	return endpoint{}
}

// An int scalar is not bracketed: only slice params repeat under name[].
func TestBuilderHandlesIntScalarParams(t *testing.T) {
	srv, queries := serve(t, flatBody)

	e := findEndpoint(t, "common", "pricing-models")
	runCmd(t, "common", e, srv.URL, "--partner-id", "3")

	// Scalars are not bracketed: only slice params repeat under name[].
	if (*queries)[0] != "partner_id=3" {
		t.Errorf("query = %q, want %q", (*queries)[0], "partner_id=3")
	}
}

func TestBuilderOmitsSearchWhenNoSearch(t *testing.T) {
	e := findEndpoint(t, "profile-attributes", "recency-limits")
	cmd := e.command("profile-attributes")

	if cmd.Flags().Lookup("search") != nil {
		t.Error("a noSearch read should not register --search")
	}
}

// --search is a contains match on the label for most catalogs, but a few
// search another column, and a user searching the label there gets "no
// results". Their flag help says which column instead.
func TestSearchHelpNamesTheColumnSearched(t *testing.T) {
	for _, tc := range []struct {
		group, item, want string
	}{
		{"demographics", "genders", "value code"},
		{"demographics", "marital-statuses", "value code"},
		{"demographics", "incomes", "value code"},
		{"apps", "bundle-ids", "app name"},
		{"poi", "locations", "name or address"},
		// ages carries its name as both value and label.
		{"demographics", "ages", "item label"},
		{"poi", "brands", "item label"},
	} {
		e := findEndpoint(t, tc.group, tc.item)
		flag := e.command(tc.group).Flags().Lookup("search")
		if flag == nil {
			t.Errorf("%s %s has no --search", tc.group, tc.item)
			continue
		}
		if !strings.Contains(flag.Usage, tc.want) {
			t.Errorf("%s %s --search help = %q, want it to name %q", tc.group, tc.item, flag.Usage, tc.want)
		}
		// The gender example says nothing about a marital or income code.
		if tc.item != "genders" && strings.Contains(flag.Usage, "female") {
			t.Errorf("%s %s --search help borrows the gender example: %q", tc.group, tc.item, flag.Usage)
		}
	}
}

// recency-limits rows are {start_limit, end_limit}: nothing output.ID can
// print, so --quiet used to fail after the round trip with "response carried
// no id" and exit 1. It is refused up front instead, pointing at --json.
func TestQuietRefusedOnRecencyLimits(t *testing.T) {
	quiet(t)
	srv, got := stub(t, `{"status":"success","code":200,"data":[{"start_limit":"2024-01-01","end_limit":"2026-06-30"}]}`)

	e := findEndpoint(t, "profile-attributes", "recency-limits")
	_, _, err := run(t, e.command("profile-attributes"), srv)
	if err == nil || !strings.Contains(err.Error(), "does not apply") || !strings.Contains(err.Error(), "--json") {
		t.Fatalf("err = %v, want a refusal pointing at --json", err)
	}
	if exitCode(err, nil, true) != 2 {
		t.Errorf("exit = %d, want 2", exitCode(err, nil, true))
	}
	if len(got.paths) != 0 {
		t.Errorf("refusal should cost no round trip, got %v", got.paths)
	}
}

// The API rejects page=0 rather than treating it as unset, so the reference
// reads refuse it as the flag parses, the way listFlags already does for the
// resource indexes. Cobra reports it before RunE, so nothing is sent.
func TestReferencePageFlagsRefuseZero(t *testing.T) {
	for _, args := range [][]string{{"--page", "0"}, {"--per-page", "0"}, {"--page", "-1"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			srv, got := stub(t, pagedEnvelope)

			e := findEndpoint(t, "apps", "categories")
			_, _, err := run(t, e.command("apps"), srv, args...)
			if err == nil || !strings.Contains(err.Error(), "must be 1 or more") {
				t.Fatalf("err = %v, want the flag to refuse it", err)
			}
			if len(got.paths) != 0 {
				t.Errorf("should cost no round trip, got %v", got.paths)
			}
		})
	}
}

// dummy is a stand-in value for a required flag.
func dummy(k kind) string {
	switch k {
	case num:
		return "3"
	case nums:
		return "1"
	default:
		return "US"
	}
}

// The two response shapes the reference reads use.
const (
	flatEnvelope  = `{"status":"success","code":200,"message":"Resources fetched successfully.","data":[{"value":"US","text":"United States (US)"}]}`
	pagedEnvelope = `{"status":"success","code":200,"message":"Resources fetched successfully.","data":{"items":[{"value":"US","text":"United States (US)"}],"pagination":{"current_page":1,"per_page":500,"total":1,"last_page":1}}}`
)

// TestEveryEndpointWorksWithJSON is the ticket's done-when: every endpoint
// reachable, each printing a usable envelope under --json.
func TestEveryEndpointWorksWithJSON(t *testing.T) {
	for _, g := range referenceGroups {
		for _, e := range g.endpoints {
			t.Run(g.name+"/"+e.item, func(t *testing.T) {
				body := flatEnvelope
				if e.paged {
					body = pagedEnvelope
				}

				var gotPath string
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					gotPath = r.URL.Path
					w.Header().Set("Content-Type", "application/json")
					io.WriteString(w, body)
				}))
				t.Cleanup(srv.Close)

				var args []string
				for _, p := range e.params {
					if p.required {
						value := dummy(p.kind)
						if len(p.values) > 0 {
							value = p.values[0] // a fixed set refuses any other value before sending
						}
						args = append(args, "--"+flagName(p.name), value)
					}
				}

				jsonOutput = true
				t.Cleanup(func() { jsonOutput = false })

				out := runCmd(t, g.name, e, srv.URL, args...)

				segment := e.path
				if segment == "" {
					segment = e.item
				}
				wantPath := "/api/v2" + referencePrefix + g.name + "/" + segment
				if gotPath != wantPath {
					t.Errorf("hit %s, want %s", gotPath, wantPath)
				}

				// The whole envelope, parseable: what makes '| jq .data' work.
				var env struct {
					Status  string          `json:"status"`
					Code    int             `json:"code"`
					Message string          `json:"message"`
					Data    json.RawMessage `json:"data"`
				}
				if err := json.Unmarshal([]byte(out), &env); err != nil {
					t.Fatalf("stdout is not valid JSON: %v\n%s", err, out)
				}
				if env.Status != "success" || env.Code != 200 {
					t.Errorf("envelope lost its status/code: %+v", env)
				}
				if len(env.Data) == 0 {
					t.Error("envelope has no data field")
				}
			})
		}
	}
}

// A paginated read fetches one page and says so on stderr.
func TestPagedReadFetchesExactlyOnePage(t *testing.T) {
	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, pagedEnvelopeMultiPage)
	}))
	t.Cleanup(srv.Close)

	e := findEndpoint(t, "apps", "categories")
	out := runCmd(t, "apps", e, srv.URL)

	if requests != 1 {
		t.Errorf("made %d requests, want exactly 1", requests)
	}
	// Page 1 only, not the 3881310 rows the envelope claims exist.
	if lines := strings.Count(strings.TrimSpace(out), "\n") + 1; lines != 2 {
		t.Errorf("got %d output lines, want 2:\n%s", lines, out)
	}
}

func TestNoAllFlagIsRegistered(t *testing.T) {
	for _, g := range referenceGroups {
		for _, e := range g.endpoints {
			if e.command(g.name).Flags().Lookup("all") != nil {
				t.Errorf("%s/%s registers --all; reads are one page per call", g.name, e.item)
			}
		}
	}
}

const pagedEnvelopeMultiPage = `{"status":"success","code":200,"message":"ok","data":{"items":[{"value":"X","text":"X"}],"pagination":{"current_page":1,"per_page":500,"total":3881310,"last_page":7763}}}`

// A short list of scalars, like a datastream's dataset_types, reads inline as
// it does in the resource lists; a list of objects, or an empty one, is still
// counted, and an {id, name} object is left as it was.
func TestReferenceTableShowsScalarListsInline(t *testing.T) {
	srv, _ := serve(t, `{"status":"success","code":200,"message":"ok","data":[
		{"id":7,"name":"Match File","dataset_types":["poi","competitors"]},
		{"id":8,"name":"Audience File","dataset_types":[]}]}`)

	out := runCmd(t, "common", findEndpoint(t, "common", "datastreams"), srv.URL, "--partner-id", "3")

	if !strings.Contains(out, "poi, competitors") {
		t.Errorf("dataset_types not inline:\n%s", out)
	}
	if strings.Contains(out, "[2 items]") {
		t.Errorf("a list of two strings is still counted:\n%s", out)
	}
	if !strings.Contains(out, "[0 items]") {
		t.Errorf("an empty list should still say it is empty:\n%s", out)
	}

	srv, _ = serve(t, `{"status":"success","code":200,"message":"ok","data":[
		{"id":12,"name":"Acme Production","partner":{"id":3,"name":"Acme DSP"},
		 "tags":[{"id":1,"text":"a"},{"id":2,"text":"b"}]}]}`)

	out = runCmd(t, "common", findEndpoint(t, "common", "endpoint-connections"), srv.URL)

	if !strings.Contains(out, "[2 items]") {
		t.Errorf("a list of objects should be counted:\n%s", out)
	}
	if !strings.Contains(out, "{...}") || strings.Contains(out, "Acme DSP") {
		t.Errorf("an {id, name} object should render as before:\n%s", out)
	}
}

// iab-subcategories reads --category-ids as ids or as codes by the first
// value alone and silently drops every value of the other kind, so a mix is
// refused before anything is sent. One kind, either kind, still goes through.
func TestIabSubcategoriesRefusesMixedIdsAndCodes(t *testing.T) {
	e := findEndpoint(t, "web", "iab-subcategories")

	for _, args := range [][]string{
		{"--category-ids", "12", "--category-ids", "19"},
		{"--category-ids", "IAB2", "--category-ids", "IAB3"},
	} {
		srv, queries := serve(t, flatBody)
		runCmd(t, "web", e, srv.URL, args...)
		if len(*queries) != 1 {
			t.Errorf("%v: got %d requests, want 1", args, len(*queries))
		}
	}

	srv, queries := serve(t, flatBody)
	t.Setenv("INTUIZI_API_TOKEN", "test-token")
	previous := baseURLFlag
	baseURLFlag = srv.URL
	t.Cleanup(func() { baseURLFlag = previous })

	cmd := e.command("web")
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"--category-ids", "12", "--category-ids", "IAB3"})
	cmd.SetContext(context.Background())
	err := cmd.Execute()

	var ue usageError
	if !errors.As(err, &ue) {
		t.Fatalf("err = %v, want a usageError", err)
	}
	for _, want := range []string{"--category-ids", "12", "IAB3"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want it to mention %q", err, want)
		}
	}
	if len(*queries) != 0 {
		t.Errorf("a mixed list must cost no round trip, got %v", *queries)
	}
}

// connectivityNetworksBody is the networks catalog in the shape the API
// documents: value, text, kind and the technologies of a home network.
const connectivityNetworksBody = `{"status":"success","code":200,"message":"ok","data":{"items":[` +
	`{"value":"Starlink","text":"Starlink","kind":"home","technologies":["Satellite"]},` +
	`{"value":"Starry","text":"Starry","kind":"home","technologies":["Fixed wireless"]}],` +
	`"pagination":{"current_page":1,"per_page":500,"total":2,"last_page":1}}}`

// The Connectivity networks read: its own path, --kind lower-cased into the
// API's kind, --search and the paging flags in the API's spelling.
func TestConnectivityNetworksPathAndQuery(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, ""},
		{[]string{"--kind", "home"}, "kind=home"},
		{[]string{"--kind", " Mobile "}, "kind=mobile"},
		{[]string{"--kind", "home", "--search", "star", "--page", "2", "--per-page", "100"},
			"kind=home&page=2&per_page=100&search=star"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			var path string
			var queries []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				path = r.URL.Path
				queries = append(queries, r.URL.RawQuery)
				w.Header().Set("Content-Type", "application/json")
				io.WriteString(w, connectivityNetworksBody)
			}))
			t.Cleanup(srv.Close)

			out := runCmd(t, "connectivity", findEndpoint(t, "connectivity", "networks"), srv.URL, tc.args...)

			if want := "/api/v2/analyses/reference/connectivity/networks"; path != want {
				t.Errorf("path = %q, want %q", path, want)
			}
			if len(queries) != 1 || queries[0] != tc.want {
				t.Errorf("queries = %q, want [%q]", queries, tc.want)
			}
			// The technologies read as one cell, not "[1 items]".
			if !strings.Contains(out, "Starlink") || !strings.Contains(out, "Fixed wireless") {
				t.Errorf("table should list the networks and their technologies:\n%s", out)
			}
		})
	}
}

// --kind takes home or mobile only. Any other value is refused before the
// round trip: the API would answer a 422, or an empty list for a typo.
func TestConnectivityNetworksRefusesAnUnknownKind(t *testing.T) {
	srv, queries := serve(t, connectivityNetworksBody)
	t.Setenv("INTUIZI_API_TOKEN", "test-token")
	previous := baseURLFlag
	baseURLFlag = srv.URL
	t.Cleanup(func() { baseURLFlag = previous })

	cmd := findEndpoint(t, "connectivity", "networks").command("connectivity")
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"--kind", "fiber"})
	cmd.SetContext(context.Background())
	err := cmd.Execute()

	wantUsageErr(t, err, "--kind", "fiber", "home", "mobile")
	if len(*queries) != 0 {
		t.Errorf("an unknown kind must cost no round trip, got %v", *queries)
	}
}
