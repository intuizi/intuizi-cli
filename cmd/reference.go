package cmd

import (
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/intuizi/intuizi-cli/internal/output"
)

// Every documented reference read, as a table rather than one function per
// endpoint: endpoint.command in reference_run.go turns each row into a cobra
// command.
//
// Adding a row also needs an update to wantPaths in reference_test.go.
// Contracts: docs-src/content/api/v2 in intuizi-console.

// kind decides a param's flag type and how it is written into the query. Array
// params repeat under a "[]"-suffixed key; a comma-joined value would arrive as
// one string.
type kind int

const (
	str kind = iota
	num
	strs
	nums
)

// param is one endpoint-specific query parameter, named exactly as the API wants
// it; flagName derives the flag. search, page and per_page are never listed -
// they come from the noSearch and paged fields.
type param struct {
	name     string
	kind     kind
	required bool
	help     string

	// oneKind marks a strs param that takes ids or codes but not both at
	// once: the API reads every value as the kind of the first and silently
	// drops the rest, so a mix is refused before it is sent.
	oneKind bool

	// values, on a str param, is the fixed set it takes, lower case: the
	// shell completes them, and any other value is refused before it is sent.
	values []string

	// min and max bound a num param when either is set (min alone means "min
	// or more"); a value outside them is refused before it is sent.
	min, max int
}

// endpoint is one reference read. path is set only where the URL segment differs
// from the command name. paged adds --page and --per-page; noSearch drops
// --search, and such a read takes no parameters unless paramsWithoutSearch is
// set. searchHelp replaces the --search help where the API matches a column
// other than the label. noID marks rows that carry neither id nor value, so
// --quiet is refused before the round trip rather than failing after it.
type endpoint struct {
	item       string
	path       string
	short      string
	paged      bool
	noSearch   bool
	searchHelp string
	noID       bool
	params     []param

	// paramsWithoutSearch says, on a noSearch row, that it takes parameters on
	// purpose; without it a noSearch row must have none.
	paramsWithoutSearch bool

	// empty is what an empty answer says on stderr, after "no results".
	empty string

	// long replaces short as the help text where a read needs more than a line.
	long string

	// check refuses a flag combination the per-param rules cannot see, before
	// any request.
	check func(flags *pflag.FlagSet) error

	// table, when set, shapes the default table: it returns the rows to print
	// and their columns. --json is never affected.
	table func(items []output.Record) ([]output.Record, []string)

	// detail, when set, prints the first row as one field per line (output.Detail)
	// instead of a table, for a read that always returns a single record. It
	// returns the record and the order of its fields. --json is never affected.
	detail func(items []output.Record) (output.Record, []string)
}

// Where --search is not a plain match on the label of one page.
const (
	// Each catalog its own example: the codes look nothing alike.
	searchGenderCode  = "Case-insensitive contains match on the value code (F, not female)"
	searchMaritalCode = "Case-insensitive contains match on the value code (M, not married)"
	searchIncomeCode  = "Case-insensitive contains match on the value code in the value column,\nnot the text label"
	searchAppName     = "Case-insensitive contains match on the app name"
	searchNameAddr    = "Case-insensitive contains match on the name or address"
	searchSkusBrand   = "Case-insensitive contains match on the brand name; names that start\nwith it come first"
	// Neither SKUs read below is paged: a search answers at most this many rows.
	searchSkusCategory = "Case-insensitive contains match on the category name, at every level\n(at most 100 rows)"
	searchSkusDevice   = "Case-insensitive contains match on the value (at most 500 rows, the\nmost orders first)"
	// The bundle id is a binary column on the API's side: its match keeps case.
	searchAudioApp    = "Case-insensitive contains match on the app name, or a contains match\non the bundle id (case kept), names that start with it first"
	searchAudioSeries = "Case-insensitive contains match on the series name, names that start\nwith it first"
	searchAudioDevice = "Case-insensitive contains match on the value"
)

// audioEmptyNote is what an empty audio read adds: the catalogs answer empty to
// an account without the dataset, and before their first nightly update.
const audioEmptyNote = "an account without the Audio dataset reads nothing, and so does any account " +
	"before the first nightly update"

// referenceGroup is one URL segment below /analyses/reference: reference <group> <item>.
// path overrides name as that URL segment, so a group can be typed the way the
// console names it even where the API spells it differently.
type referenceGroup struct {
	name      string
	path      string
	short     string
	endpoints []endpoint
}

var referenceGroups = []referenceGroup{
	{
		name:  "common",
		short: "Catalogs shared across every dataset type",
		endpoints: []endpoint{
			{item: "dataset-types", short: "Dataset types an audience can be built from"},
			{item: "countries", short: "Countries", params: []param{
				{name: "datasetType", kind: str, help: "Limit to one dataset type (e.g. WebDomain)"},
			}},
			{item: "states", short: "States, for the given countries", params: []param{
				{name: "countries", kind: strs, required: true, help: "Country codes, ISO-3 (e.g. USA)"},
			}},
			{item: "cities", short: "Cities, for the given states", params: []param{
				{name: "states", kind: strs, required: true, help: "State codes (e.g. NY)"},
				{name: "dmas", kind: strs, help: "Narrow by DMA label"},
			}},
			{item: "dmas", short: "DMAs, for the given countries", params: []param{
				{name: "countries", kind: strs, required: true, help: "Country codes, ISO-3 (e.g. USA)"},
				{name: "states", kind: strs, help: "Narrow by state code"},
				{name: "cities", kind: strs, help: "Narrow by city name"},
			}},
			{item: "zipcodes", short: "Zip codes, for the given cities", paged: true, params: []param{
				{name: "cities", kind: strs, required: true, help: "City names (e.g. Los Angeles)"},
				{name: "states", kind: strs, help: "Narrow by state code"},
				{name: "dmas", kind: strs, help: "Narrow by DMA label"},
				{name: "countries", kind: strs, help: "Narrow by country code, ISO-3 (e.g. USA)"},
			}},
			{item: "operators", short: "Boolean operators for combining datasets"},
			{item: "languages", short: "Languages", paged: true},
			{item: "signal-providers", short: "Signal providers for a dataset type", params: []param{
				{name: "dataType", kind: str, required: true, help: "Dataset type (e.g. WebDomain)"},
			}},
			{item: "endpoint-partners", short: "Activation endpoint partners"},
			{item: "endpoint-connections", short: "Your company's endpoint connections"},
			{item: "pricing-models", short: "Pricing models for an endpoint partner", params: []param{
				{name: "partner_id", kind: num, required: true, help: "Endpoint partner id"},
			}},
			{item: "datastreams", short: "Datastreams for an endpoint partner", params: []param{
				{name: "partner_id", kind: num, required: true, help: "Endpoint partner id"},
			}},
			// Not the datastreams above: those are a partner's delivery
			// outputs, these are the charts an audience can draw as it builds.
			{item: "datastream-visualizations", short: "Data stream visualizations an audience can draw", params: []param{
				{name: "dataset_type", kind: str, help: "Only the streams a dataset of this type accepts (e.g. POI)"},
			}},
			{item: "schedule-frequencies", short: "Schedule frequencies"},
			{item: "schedule-windows", short: "Schedule date windows"},
			{item: "schedule-endings", short: "Schedule ending rules"},
		},
	},
	{
		name:  "poi",
		short: "POI segments, categories, brands and locations",
		endpoints: []endpoint{
			{item: "segments", short: "POI segments"},
			{item: "categories", short: "POI categories", params: []param{
				{name: "segments", kind: nums, help: "Segment ids to cascade from"},
			}},
			{item: "brands", short: "POI brands", params: []param{
				{name: "categories", kind: nums, help: "Category ids to cascade from"},
			}},
			{item: "locations", short: "POI locations", paged: true, searchHelp: searchNameAddr, params: []param{
				{name: "brands", kind: nums, help: "Brand ids to cascade from"},
			}},
		},
	},
	{
		name:  "apps",
		short: "App categories, tags, OSes, bundle ids and taxonomies",
		endpoints: []endpoint{
			{item: "categories", short: "App categories", paged: true},
			{item: "tags", short: "App tags", paged: true},
			{item: "os", short: "App operating systems"},
			{item: "bundle-ids", short: "App bundle ids", paged: true, searchHelp: searchAppName, params: []param{
				{name: "categories", kind: nums, help: "Category ids to filter by"},
				{name: "taxonomies", kind: nums, help: "Taxonomy ids to filter by (takes precedence over categories)"},
			}},
			{item: "taxonomies", short: "App taxonomies", paged: true, params: []param{
				{name: "categories", kind: nums, help: "Category ids to filter by"},
			}},
		},
	},
	{
		name:  "ctv",
		short: "Connected TV vendors, content, channels and devices",
		endpoints: []endpoint{
			{item: "vendors", short: "CTV vendors"},
			{item: "content-types", short: "CTV content types"},
			{item: "content-genres", short: "CTV content genres"},
			{item: "channel-names", short: "CTV channel names"},
			{item: "device-types", short: "CTV device types", paged: true},
			{item: "device-makes", short: "CTV device makes", paged: true},
			{item: "device-oses", short: "CTV device operating systems", paged: true},
			{item: "connection-types", short: "CTV connection types", paged: true},
			{item: "isps", short: "CTV ISPs and carriers", paged: true},
			{item: "series", short: "CTV series", paged: true},
		},
	},
	{
		name:  "connectivity",
		short: "Home internet networks and mobile carriers",
		endpoints: []endpoint{
			// Curated brands only: a Connectivity dataset with no networks
			// reads every network of its kind, listed here or not.
			{item: "networks", short: "Networks a Connectivity dataset can name", paged: true, params: []param{
				{name: "kind", kind: str, values: networkKinds,
					help: "home (home internet networks) or mobile (mobile carriers); both when left out"},
			}},
		},
	},
	{
		name:  "skus",
		short: "Merchants, brands, categories and purchase devices of online purchases",
		endpoints: []endpoint{
			// Each row's value is what a SKUs dataset takes, matched exactly
			// by the API: the merchant or brand key (the text is the name),
			// the numeric category id (with the name and its path), or the
			// device value as the dataset holds it, upper case (IOS).
			{item: "merchants", short: "Merchants a SKUs dataset can name, most orders first"},
			// categories is one comma-separated string, not nums: the API
			// splits a string on commas and takes an array too.
			{item: "brands", short: "Product brands a SKUs dataset can name", paged: true, searchHelp: searchSkusBrand,
				params: []param{{name: "categories", kind: str,
					help: "comma-separated category ids: only the brands with orders under them"}}},
			{item: "categories", short: "Product categories a SKUs dataset can name (a tree)",
				searchHelp: searchSkusCategory, params: []param{
					{name: "parent_id", kind: num, help: "list the children of this category (the top level when left out)"},
				}},
			{item: "device-values", short: "Purchase-device values a SKUs dataset can name",
				searchHelp: searchSkusDevice, params: []param{
					{name: "field", kind: str, required: true, values: []string{"type", "os", "make", "model"},
						help: "type, os, make or model"},
				}},
			{item: "coverage", short: "Days of online purchases a SKUs dataset covers", noSearch: true, noID: true,
				empty: skusEmptyNote, long: skusCoverageLong, detail: skusCoverageDetail},
			{item: "insights", short: "Spend, orders and networks by brand, merchant or category",
				noSearch: true, paramsWithoutSearch: true, empty: skusInsightsEmptyNote,
				long: skusInsightsLong, check: skusInsightsCheck,
				table: skusInsightsTable, params: []param{
					{name: "dimension", kind: str, required: true, values: skusDimensions,
						help: "what to rank: brand, merchant, category or total"},
					{name: "period", kind: str, values: []string{"7", "30", "90"},
						help: "days counted: 7, 30 or 90 (default 30)"},
					{name: "category", kind: num, min: 1,
						help: "count only orders under this category id (1 or more; see reference skus categories)"},
					{name: "merchant", kind: str,
						help: "count only this merchant key (see reference skus merchants); not with --dimension merchant"},
					{name: "limit", kind: num, min: 1, max: 50, help: "rows to return, 1 to 50 (default 20)"},
				}},
		},
	},
	{
		name:  "audio",
		short: "Audio formats, apps, podcast series, and device values of audio ad requests",
		endpoints: []endpoint{
			// Each row's value is what an Audio dataset takes: the format
			// code, the bundle id, the series key, or the device value as
			// stored. The text is the name.
			{item: "feeds", short: "Audio formats an Audio dataset can name", empty: audioEmptyNote},
			{item: "apps", short: "Apps an Audio dataset can name, most devices first", paged: true,
				searchHelp: searchAudioApp, empty: audioEmptyNote},
			{item: "series", short: "Podcast series an Audio dataset can name, most devices first", paged: true,
				searchHelp: searchAudioSeries, empty: audioEmptyNote},
			{item: "device-values", short: "Device and connection values an Audio dataset can name",
				searchHelp: searchAudioDevice, empty: audioEmptyNote, params: []param{
					{name: "field", kind: str, required: true, values: []string{"type", "os", "make", "connection"},
						help: "type, os, make, or connection"},
				}},
		},
	},
	{
		name:  "web",
		short: "IAB categories, web domains, browsers and devices",
		endpoints: []endpoint{
			{item: "iab-categories", short: "IAB categories"},
			{item: "iab-subcategories", short: "IAB subcategories", params: []param{
				{name: "category_ids", kind: strs, oneKind: true,
					help: "Parent IAB category ids or codes, one kind per call"},
			}},
			{item: "domains", short: "Web domains", paged: true, params: []param{
				{name: "category_codes", kind: strs, help: "IAB category codes (e.g. IAB2)"},
				{name: "subcategory_codes", kind: strs, help: "IAB subcategory codes (e.g. IAB2-1); takes precedence over category codes"},
			}},
			{item: "ref-domains", short: "Referrer domains", paged: true},
			{item: "browsers", short: "Browsers", paged: true},
			{item: "device-types", short: "Web device types", paged: true},
			{item: "device-makes", short: "Web device makes", paged: true},
			{item: "device-oses", short: "Web device operating systems", paged: true},
		},
	},
	{
		name:  "transactions",
		path:  "affinity-transactions",
		short: "Affinity purchase categories, brands and demographics",
		endpoints: []endpoint{
			{item: "categories", short: "Affinity categories"},
			{item: "subcategories", short: "Affinity subcategories", paged: true, params: []param{
				{name: "categories", kind: nums, help: "Affinity category ids to cascade from"},
			}},
			{item: "brands", short: "Affinity brands", paged: true, params: []param{
				{name: "categories", kind: nums, help: "Affinity category ids to cascade from"},
				{name: "subcategories", kind: strs, help: "Subcategories to cascade from"},
			}},
			{item: "incomes", short: "Affinity income bands", paged: true},
			{item: "ages", short: "Affinity age bands", paged: true},
			{item: "genders", short: "Affinity genders", paged: true},
			{item: "ethnicities", short: "Affinity ethnicities", paged: true},
		},
	},
	{
		name:  "demographics",
		short: "Gender, age, marital status and income dictionaries",
		endpoints: []endpoint{
			// These three search the value code, not the description shown
			// as the label; ages carries its name as both.
			{item: "genders", short: "Demographic genders", paged: true, searchHelp: searchGenderCode},
			{item: "ages", short: "Demographic age ranges", paged: true},
			{item: "marital-statuses", short: "Demographic marital statuses", paged: true, searchHelp: searchMaritalCode},
			{item: "incomes", short: "Demographic income ranges", paged: true, searchHelp: searchIncomeCode},
		},
	},
	{
		name:  "profile-attributes",
		short: "Profile attribute categories, keys, values and date bounds",
		endpoints: []endpoint{
			{item: "categories", short: "Profile attribute categories", paged: true},
			{item: "keys", short: "Profile attribute keys", paged: true, params: []param{
				{name: "category_ids", kind: nums, help: "Category ids to cascade from"},
			}},
			{item: "values", short: "Profile attribute values", paged: true, params: []param{
				{name: "category_ids", kind: nums, help: "Category ids to cascade from"},
				{name: "key", kind: str, help: "The key to cascade from"},
			}},
			// A read with no query parameters at all, search included, whose
			// rows - {start_limit, end_limit} - have nothing --quiet could
			// print.
			{item: "recency-limits", short: "The delivered quarter window dates must fall inside", noSearch: true, noID: true},
		},
	},
	{
		name:  "deidentified",
		short: "Signal fields a deidentified delivery can carry",
		endpoints: []endpoint{
			{item: "fields", short: "Deidentified signal fields", params: []param{
				{name: "group", kind: str, help: "Narrow to one group, using a group value from this same read"},
			}},
		},
	},
	{
		name:  "cohorts",
		short: "Your company's completed cohorts",
		endpoints: []endpoint{
			// The URL segment really is get-cohorts.
			{item: "list", path: "get-cohorts", short: "Completed cohorts"},
		},
	},
}

var referenceCmd = &cobra.Command{
	Use:   "reference",
	Short: "Access reference data",
	Long: `Read the catalogs an audience payload is built from.

Every reference read is a GET with no side effects, so these are safe to explore.
Ids and values collected here are what 'intuizi audiences create' expects. The
one exception is 'web iab-categories': its value is the IAB code that 'web
domains --category-codes' takes, and a WebDomain audience takes the number in
its id column instead.

    intuizi reference common dataset-types
    intuizi reference common states --countries USA
    intuizi reference apps categories --search fitness
    intuizi reference connectivity networks --kind home
    intuizi reference skus brands --search dove
    intuizi reference audio apps --search pod
    intuizi reference web domains --category-codes IAB2 --json

Each read accepts --search, a case-insensitive contains match, except
profile-attributes recency-limits, skus coverage and skus insights, which take
no search. Most reads
match the item label. The demographics genders, marital-statuses and incomes
match the value code instead (--search F, not female), apps bundle-ids matches
the app name, and poi locations matches the name or address. skus brands
matches the brand name and lists the names that start with the search first.
Paginated reads add --page and --per-page, and return one page per call.

The skus catalogs return a value, the key a SKUs dataset takes, and a text,
the name. Send the value: the API matches a key exactly.

The audio catalogs return a value, the key an Audio dataset takes, and a text,
the name.`,
}

func init() {
	rootCmd.AddCommand(referenceCmd)
}
