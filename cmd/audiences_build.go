package cmd

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/intuizi/intuizi-cli/internal/api"
	"github.com/intuizi/intuizi-cli/internal/output"
)

// Catalogs the create flags resolve against, mirroring the equivalent
// 'intuizi reference <group> <item>'.
const (
	brandsPath        = referencePrefix + "poi/brands"
	providersPath     = referencePrefix + "common/signal-providers"
	iabCategoriesPath = referencePrefix + "web/iab-categories"
	networksPath      = referencePrefix + "connectivity/networks"
)

// categoryCatalog is where --category resolves and where the ids then go.
// Both differ per type: WebDomain keeps its categories under web/iab-categories
// and reads them from iab_category_codes, not categories.
type categoryCatalog struct {
	path string
	key  string
}

var categoryCatalogs = map[string]categoryCatalog{
	"POI":                  {referencePrefix + "poi/categories", "categories"},
	"Apps":                 {referencePrefix + "apps/categories", "categories"},
	"AffinityTransactions": {referencePrefix + "affinity-transactions/categories", "categories"},
	"WebDomain":            {iabCategoriesPath, "iab_category_codes"},
	// SKUs: the Google Product Taxonomy with finer levels; a search reads every level.
	"SKUs": {skusCategoriesPath, "categories"},
}

// categoryFor rejects types with no category catalog, rather than sending a
// field the API would ignore.
func categoryFor(dsType string) (categoryCatalog, error) {
	if c, ok := categoryCatalogs[dsType]; ok {
		return c, nil
	}
	valid := make([]string, 0, len(categoryCatalogs))
	for k := range categoryCatalogs {
		valid = append(valid, k)
	}
	sort.Strings(valid)
	return categoryCatalog{}, usageErr("--category applies to " +
		strings.Join(valid, ", ") + ", not " + dsType)
}

// resolveOne insists on exactly one match. A guessed id builds an audience
// that completes with no devices and no error. ReadList takes both catalog
// shapes, so nothing here switches on that.
func resolveOne(ctx context.Context, c *api.Client, path, search, what string) (any, error) {
	items, pg, err := api.ReadList[output.Record](ctx, c, path, searchValues(path, search))
	if err != nil {
		return nil, err
	}

	switch len(items) {
	case 1:
		return catalogValue(items[0], path)
	case 0:
		return nil, usageErr(fmt.Sprintf("no %s match %q", what, search))
	default:
		// The search is a substring match, so "Example Coffee" also returns
		// "Example Coffee Reserve". One exact label is the one that was meant,
		// but only if every match came back: its twin may be on the next page.
		// The SKUs categories search is not paged and stops at 100 rows, so
		// a full answer is partial too.
		capped := path == skusCategoriesPath && len(items) >= skusCategoriesSearchCap
		partial := pg != nil && pg.Total > len(items)
		if exact := exactMatches(items, search, path); len(exact) == 1 && !partial && !capped {
			return catalogValue(exact[0], path)
		}
		// Ids too: the fix is usually to pass one.
		var b strings.Builder
		switch {
		case partial:
			// A paged catalog answered one page; the rest are not listed.
			fmt.Fprintf(&b, "%d %s match %q - showing %d of %d matches, narrow the search or pass an id:",
				pg.Total, what, search, len(items), pg.Total)
		case capped:
			fmt.Fprintf(&b, "%d or more %s match %q - the search stops at %d, narrow it or pass an id:",
				len(items), what, search, len(items))
		default:
			fmt.Fprintf(&b, "%d %s match %q - narrow the search, or pass an id:",
				len(items), what, search)
		}
		for _, it := range items {
			label := catalogLabel(it)
			// A SKUs category's leaf name repeats under several parents
			// (Accessories); its path tells them apart.
			if p, ok := it["path"].(string); ok && p != "" && path == skusCategoriesPath {
				label = fmt.Sprintf("%v (%s)", label, p)
			}
			fmt.Fprintf(&b, "\n  %-8v %v", catalogID(it, path), label)
		}
		return nil, usageErr(b.String())
	}
}

// exactMatches returns rows whose label equals the search, ignoring case and
// space. Duplicates return all hits, so the caller still lists them.
//
// An IAB category's label is "CODE - name", so there the code in its value,
// or the name after the separator, is exact too: IAB1 is otherwise a contains
// match for IAB10 to IAB19 as well, and no label is ever just "IAB1".
func exactMatches(items []output.Record, search, path string) []output.Record {
	want := strings.ToLower(strings.TrimSpace(search))
	same := func(v any) bool {
		s, ok := v.(string)
		return ok && strings.ToLower(strings.TrimSpace(s)) == want
	}
	var hits []output.Record
	for _, it := range items {
		label := catalogLabel(it)
		match := same(label)
		if !match && path == iabCategoriesPath {
			name := ""
			if s, ok := label.(string); ok {
				if _, after, found := strings.Cut(s, " - "); found {
					name = after
				}
			}
			match = same(it["value"]) || same(name)
		}
		if match {
			hits = append(hits, it)
		}
	}
	return hits
}

// catalogID is catalogValue for a listing, where a row with no id is still
// worth showing rather than aborting the message.
func catalogID(r output.Record, path string) any {
	v, err := catalogValue(r, path)
	if err != nil {
		return "?"
	}
	return v
}

// catalogLabel reads a row's label from either catalog shape.
func catalogLabel(r output.Record) any {
	for _, k := range []string{"text", "name"} {
		if v := r[k]; v != nil {
			return v
		}
	}
	return "?"
}

// catalogValue reads a row's id. Catalogs answer with value/text or id/name,
// and a missing one would marshal as null - which the API ignores, leaving an
// audience that completes with no devices. IAB category rows carry both: the
// code (IAB2) as value, for 'reference web domains --category-codes', and the
// catalog id as id, which is what iab_category_codes takes. The code is a 422.
func catalogValue(r output.Record, path string) (any, error) {
	keys := []string{"value", "id"}
	if path == iabCategoriesPath {
		keys = []string{"id", "value"}
	}
	for _, k := range keys {
		if v := r[k]; v != nil {
			return v, nil
		}
	}
	return nil, fmt.Errorf("a row from %s carries no value or id", path)
}

// resolveOrID takes a name or the id itself; names are never purely numeric.
// No catalog filters by id, so an id is only checked for sign: zero and
// negatives stop here, like parseID, rather than building an empty audience.
// flag is the flag the value came from, for the error.
func resolveOrID(ctx context.Context, c *api.Client, path, flag, value, what string) (any, error) {
	if id, err := strconv.Atoi(value); err == nil {
		if id <= 0 {
			return nil, usageErr(fmt.Sprintf("%s %s is not a valid id; ids are positive, or pass a name",
				flag, value))
		}
		return id, nil
	}
	return resolveOne(ctx, c, path, value, what)
}

// allProviders backs the --provider default: every provider for the type.
// Sets differ per type, so no cache.
func allProviders(ctx context.Context, c *api.Client, dataType string) ([]any, error) {
	query := url.Values{}
	query.Set("dataType", dataType)

	items, _, err := api.ReadList[output.Record](ctx, c, providersPath, query)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("no signal providers for dataset type %q", dataType)
	}

	values := make([]any, 0, len(items))
	for _, it := range items {
		v, err := catalogValue(it, providersPath)
		if err != nil {
			return nil, err
		}
		values = append(values, v)
	}
	return values, nil
}

// checkProviders keeps --provider to the type's catalog, in the order given.
// The API does not reject an id outside it: the audience completes with zero
// devices, which is what the help warns about, and a typo is the likeliest
// way there.
func checkProviders(given []string, catalog []any, dataType string) ([]any, error) {
	valid := make([]string, 0, len(catalog))
	known := make(map[string]bool, len(catalog))
	for _, v := range catalog {
		// Compared as text: catalog values decode as json.Number or string.
		s := fmt.Sprint(v)
		valid = append(valid, s)
		known[s] = true
	}
	out := make([]any, 0, len(given))
	for _, p := range given {
		if !known[p] {
			return nil, usageErr(fmt.Sprintf("--provider %s is not a signal provider for %s; one of %s",
				p, dataType, strings.Join(valid, ", ")))
		}
		out = append(out, p)
	}
	return out, nil
}

// datasetTypes maps a lowercased type to the API's spelling, which varies and
// is not guessable. Hardcoded because dataset-types comes back empty on
// unprovisioned accounts.
var datasetTypes = map[string]string{
	"poi":                  "POI",
	"webdomain":            "WebDomain",
	"ctv":                  "CTV",
	"apps":                 "Apps",
	"cohorts":              "Cohorts",
	"affinitytransactions": "AffinityTransactions",
	"demographics":         "Demographics",
	"deidentified":         "Deidentified",
	"profileattributes":    "ProfileAttributes",
	"origin":               "Origin",
	"connectivity":         "Connectivity",
	"skus":                 "SKUs",
	"audio":                "Audio",
}

// fileOnlyTypes are the types no flag set can build, with what stops them.
// Each requires a field no flag writes, and Demographics also rejects the
// dates and signal providers the flag path always sends, so every body the
// flags could produce is a sure 422. They go through --file instead.
var fileOnlyTypes = map[string]string{
	"Cohorts":           "it needs a cohort_id, which no flag writes",
	"Demographics":      "it needs at least one demographic filter (genders, ages, marital_statuses or incomes), which no flag writes, and it rejects the dates and signal providers the flags always send",
	"ProfileAttributes": "it needs profile_attributes rows or profile_attribute_groups (category_id, key and value_ids), which no flag writes",
}

// flagTypes are the --type values the flag path builds: every dataset type
// but fileOnlyTypes. Completion offers these, so a completed value is never
// one the command then refuses.
func flagTypes() []string {
	var out []string
	for _, k := range sortedKeys(datasetTypes) {
		if _, fileOnly := fileOnlyTypes[datasetTypes[k]]; !fileOnly {
			out = append(out, k)
		}
	}
	return out
}

// checkFlagType refuses a type the flags cannot build, before any catalog is
// read, pointing at --file.
func checkFlagType(dsType string) error {
	if why, ok := fileOnlyTypes[dsType]; ok {
		return usageErr("--type " + dsType + " cannot be built from flags: " + why +
			"; pass the whole body with --file")
	}
	return nil
}

// canonicalType makes --type case-insensitive and rejects unknown ones.
func canonicalType(t string) (string, error) {
	if canon, ok := datasetTypes[strings.ToLower(t)]; ok {
		return canon, nil
	}
	valid := make([]string, 0, len(datasetTypes))
	for _, v := range datasetTypes {
		valid = append(valid, v)
	}
	sort.Strings(valid)
	return "", usageErr("unknown --type " + t + "; one of " + strings.Join(valid, ", "))
}

// canonicalFilters makes --filter case-insensitive, drops a repeated value and
// rejects one the API does not take, before anything is sent.
func canonicalFilters(values []string) ([]string, error) {
	out := make([]string, 0, len(values))
	for _, v := range values {
		canon := strings.ToLower(strings.TrimSpace(v))
		if !slices.Contains(poiFilters, canon) {
			return nil, usageErr("unknown --filter " + v + "; one of " + strings.Join(poiFilters, ", "))
		}
		out = append(out, canon)
	}
	return dedupe(out), nil
}

// resolveAll backs --brand-all: every match, where resolveOne insists on one.
// A multi-page catalog is refused rather than quietly taking the first page.
func resolveAll(ctx context.Context, c *api.Client, path, search, what string) ([]any, error) {
	items, pg, err := api.ReadList[output.Record](ctx, c, path, searchValues(path, search))
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, usageErr(fmt.Sprintf("no %s match %q", what, search))
	}
	if pg != nil && pg.LastPage > 1 {
		// A SKUs brand has a key, not an id.
		way := "pass ids"
		if path == skusBrandsPath {
			way = "pass the keys with --brand"
		}
		return nil, usageErr(fmt.Sprintf(
			"%q matches %d %s across %d pages - narrow the search, or %s",
			search, pg.Total, what, pg.LastPage, way))
	}

	ids := make([]any, 0, len(items))
	for _, it := range items {
		v, err := catalogValue(it, path)
		if err != nil {
			return nil, err
		}
		ids = append(ids, v)
	}
	return ids, nil
}

// audienceLocation has no dmas: no flag writes them. POI and Origin accept
// location.dmas, so a body that needs them goes through --file.
type audienceLocation struct {
	Countries []string `json:"countries,omitempty"`
	States    []string `json:"states,omitempty"`
	Cities    []string `json:"cities,omitempty"`
	Zipcodes  []string `json:"zipcodes,omitempty"`
}

// audienceDataset is typed, not a map, so a misspelled key is a compile error
// - the one mistake --file cannot catch. analysisdata is POI's brand selector;
// AffinityTransactions calls the same thing "brands", which no flag writes on
// that type.
//
// merchants, brands and max_devices_per_ip are written on a SKUs dataset only:
// catalog keys, and its Match Strictness, sent only when --match-strictness
// was given (1 to 5, so 0 is never a value). A SKUs dataset takes no
// signal_providers, so the key is left out there.
//
// The connectivity_ keys are a Connectivity dataset's own, and every one is
// left out on any other type. connectivity_min_days is sent only when
// --min-days was given (1 to 7, so 0 is never a value): without it the body
// is the one a file that leaves the key out would send.
//
// The audio_ keys are an Audio dataset's own, written there only: the format
// codes, the bundle ids and series keys the catalogs return, the device and
// connection values as the catalog stores them, and the title text as typed.
// An unset one is left out.
type audienceDataset struct {
	Type             string            `json:"type"`
	StartDate        string            `json:"start_date"`
	EndDate          string            `json:"end_date"`
	Analysisdata     []any             `json:"analysisdata,omitempty"`
	Categories       []any             `json:"categories,omitempty"`
	IABCategoryCodes []any             `json:"iab_category_codes,omitempty"`
	SignalProviders  []any             `json:"signal_providers,omitempty"`
	Location         *audienceLocation `json:"location,omitempty"`
	// Filters is a pointer so three states stay apart: nil leaves the key out
	// (the API applies its default set), a pointer to an empty slice sends
	// "filters": [] (every filter off), and a list sends exactly that list.
	Filters                  *[]string `json:"filters,omitempty"`
	ConnectivityNetworkKind  string    `json:"connectivity_network_kind,omitempty"`
	ConnectivityNetworks     []string  `json:"connectivity_networks,omitempty"`
	ConnectivityTechnologies []string  `json:"connectivity_technologies,omitempty"`
	ConnectivityMinDays      int       `json:"connectivity_min_days,omitempty"`
	Merchants                []string  `json:"merchants,omitempty"`
	Brands                   []string  `json:"brands,omitempty"`
	MaxDevicesPerIP          int       `json:"max_devices_per_ip,omitempty"`
	DeviceTypes              []string  `json:"device_types,omitempty"`
	DeviceOSes               []string  `json:"device_oses,omitempty"`
	DeviceMakes              []string  `json:"device_makes,omitempty"`
	DeviceModels             []string  `json:"device_models,omitempty"`
	ItemPriceMin             *float64  `json:"item_price_min,omitempty"`
	ItemPriceMax             *float64  `json:"item_price_max,omitempty"`
	SpendMin                 *float64  `json:"spend_min,omitempty"`
	SpendMax                 *float64  `json:"spend_max,omitempty"`
	OrdersMin                *int      `json:"orders_min,omitempty"`
	OrdersMax                *int      `json:"orders_max,omitempty"`
	SpendTopPercent          *int      `json:"spend_top_percent,omitempty"`
	AudioFeeds               []int     `json:"audio_feeds,omitempty"`
	AudioApps                []string  `json:"audio_apps,omitempty"`
	AudioDeviceTypes         []string  `json:"audio_device_types,omitempty"`
	AudioDeviceOSes          []string  `json:"audio_device_oses,omitempty"`
	AudioDeviceMakes         []string  `json:"audio_device_makes,omitempty"`
	AudioConnectionTypes     []string  `json:"audio_connection_types,omitempty"`
	AudioSeries              []string  `json:"audio_series,omitempty"`
	AudioTitleContains       string    `json:"audio_title_contains,omitempty"`
}

// audienceBody is the single-dataset payload; two datasets go through --file.
// No operator: the API stores "Single" itself, and it is not a valid input.
type audienceBody struct {
	Name             string            `json:"name"`
	Datasets         []audienceDataset `json:"datasets"`
	Analyses         map[string]bool   `json:"analyses,omitempty"`
	NetworkSwitching *networkSwitching `json:"networkswitching,omitempty"`
}

// networkSwitching is the top-level block that runs the Network Switching
// analysis on the built audience. All four keys are sent, the two defaults
// included, so the body says what was asked for, as the API's own example
// does.
type networkSwitching struct {
	NetworkType string `json:"network_type"`
	FromMonth   string `json:"from_month"`
	ToMonth     string `json:"to_month"`
	MinHomeDays int    `json:"min_home_days"`
}

// frequencyAnalyses is the analyses key --frequency sets, per dataset type:
// Visitation Frequency, Apps Frequency and Web Frequency in Audience Manager.
// Each stores the distinct-day histogram that Preview Activation sums and an
// activation's --freq-min and --freq-max filter on. No other type has one.
var frequencyAnalyses = map[string]string{
	"POI":       "frequency",
	"Apps":      "apps_frequency",
	"WebDomain": "web_frequency",
}

// poiFilters are the values --filter takes: the POI quality filters Create
// Audience accepts in a POI dataset's "filters", in the API's own spelling.
// anomalous_devices drops known bad devices, anomalous_pois drops visits to
// locations flagged as anomalous, and strict_gps (GPS Strict Filtering) drops
// every visit at a spot where more than 500 devices from one signal provider
// were seen at that location in the same month.
var poiFilters = []string{"anomalous_devices", "anomalous_pois", "strict_gps"}

// dateLayout is the payload's format. The summary "dataset" field renders
// MM/DD/YYYY on read; normalized_payload echoes this one.
const dateLayout = "2006-01-02"

// originWeeks is the window an Origin or a Connectivity audience actually
// scans. Their data is weekly, so the API widens any dates to the whole
// Monday-to-Sunday weeks they touch. Both dates are already checked by
// parseWindow.
func originWeeks(start, end string) (string, string) {
	s, _ := time.Parse(dateLayout, start)
	e, _ := time.Parse(dateLayout, end)
	// Weekday counts from Sunday = 0; the week here starts on Monday.
	back := (int(s.Weekday()) + 6) % 7
	ahead := (7 - int(e.Weekday())) % 7
	return s.AddDate(0, 0, -back).Format(dateLayout), e.AddDate(0, 0, ahead).Format(dateLayout)
}

// parseWindow catches a transposed pair, which otherwise builds an empty
// audience with nothing to explain why.
func parseWindow(start, end string) error {
	s, err := time.Parse(dateLayout, start)
	if err != nil {
		return usageErr("--start-date must be YYYY-MM-DD, not " + start)
	}
	e, err := time.Parse(dateLayout, end)
	if err != nil {
		return usageErr("--end-date must be YYYY-MM-DD, not " + end)
	}
	if e.Before(s) {
		return usageErr(fmt.Sprintf("--end-date %s is before --start-date %s", end, start))
	}
	return nil
}
