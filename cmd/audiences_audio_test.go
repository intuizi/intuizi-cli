package cmd

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/intuizi/intuizi-cli/internal/api"
)

// The Audio dataset: the devices that received audio ad requests, the flags
// that narrow them, the name lookups of --app and --series, and the four
// catalogs they read. Every value here is made up.

// audioBase is an Audio audience with a name and dates and nothing else.
var audioBase = []string{"--type", "audio", "--name", "Podcast devices",
	"--start-date", "2026-11-01", "--end-date", "2026-11-30"}

// audioBID is the made-up provider id of the example file.
const audioBID = "0123456789abcdef0123456789abcdef"

// providersAudio is the signal-providers catalog for dataType=Audio.
const providersAudio = `{"status":"success","code":200,"message":"ok","data":[` +
	`{"value":"` + audioBID + `","text":"` + audioBID + `"}]}`

// audioPage is one page of the apps or series catalog: total rows in all,
// these on the first page.
func audioPage(total int, rows ...string) string {
	last := 1
	if total > 500 {
		last = (total + 499) / 500
	}
	b, _ := json.Marshal(map[string]any{"current_page": 1, "per_page": 500, "total": total, "last_page": last})
	return `{"status":"success","code":200,"message":"ok","data":{"items":[` + strings.Join(rows, ",") +
		`],"pagination":` + string(b) + `}}`
}

// audioValues is the device-values catalog's flat answer.
func audioValues(values ...string) string {
	rows := make([]string, 0, len(values))
	for _, v := range values {
		raw, _ := json.Marshal(v)
		rows = append(rows, `{"value":`+string(raw)+`,"text":`+string(raw)+`}`)
	}
	return `{"status":"success","code":200,"message":"ok","data":[` + strings.Join(rows, ",") + `]}`
}

// audioRow is one {value, text} row of the apps or series catalog.
func audioRow(value, text string) string {
	v, _ := json.Marshal(value)
	tx, _ := json.Marshal(text)
	return `{"value":` + string(v) + `,"text":` + string(tx) + `}`
}

var (
	podPlayer      = audioRow("com.example.podplayer", "Example Pod Player")
	podPlayerPlus  = audioRow("com.example.podplayerplus", "Example Pod Player Plus")
	morningShow    = audioRow("Example Morning Show", "Example Morning Show")
	morningShowXtr = audioRow("Example Morning Show Extra", "Example Morning Show Extra")
)

// audioValidation is the API's 422 envelope with one field error.
func audioValidation(key, text string) reply {
	k, _ := json.Marshal(key)
	tx, _ := json.Marshal(text)
	return reply{status: 422, body: `{"status":"error","code":422,"message":"Validation error.","data":{"errors":{` +
		string(k) + `:[` + string(tx) + `]}}}`}
}

// notEnabled is the sentence every empty Audio lookup ends on.
const notEnabled = "If that lists nothing at all, the Audio dataset is not enabled for this account: " +
	"'intuizi reference common dataset-types' lists the types it has"

// The commands that build an Audio body from flags.
var audioCommands = []struct {
	name string
	cmd  func() *cobra.Command
}{
	{"create", audiencesCreateCommand},
	{"estimate", estimateCreateCommand},
}

// exampleAudioDataset is the dataset of examples/audience-audio.json.
func exampleAudioDataset(t *testing.T) map[string]any {
	t.Helper()
	raw, err := os.ReadFile("../examples/audience-audio.json")
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("the example is not JSON: %v", err)
	}
	return firstDataset(t, body)
}

// Every flag at once builds the dataset of the example file, key for key: the
// keys the catalogs return, the device values as stored, the format code, the
// title as typed, and every Audio provider. The reads come in a fixed order,
// the provider catalog last.
func TestAudioBodyHasTheContractKeys(t *testing.T) {
	for _, tc := range audioCommands {
		t.Run(tc.name, func(t *testing.T) {
			srv, got := stubSeq(t,
				reply{body: audioPage(1, podPlayer)},
				reply{body: audioPage(1, morningShow)},
				reply{body: audioValues("Mobile")},
				reply{body: audioValues("iOS")},
				reply{body: audioValues("Apple")},
				reply{body: audioValues("Cellular")},
				reply{body: providersAudio})

			body := dryRunBody(t, tc.cmd(), srv, with(audioBase,
				"--app", "com.example.podplayer", "--series", "Example Morning Show",
				"--device-type", "mobile", "--device-os", "ios", "--device-make", "apple",
				"--connection-type", "cellular", "--audio-feed", "3", "--title-contains", "garden",
				"--country", "USA", "--state", "TX", "--zipcode", "75001")...)

			if got, want := jsonOf(firstDataset(t, body)), jsonOf(exampleAudioDataset(t)); got != want {
				t.Errorf("dataset = %s\nwant      %s", got, want)
			}
			wantPaths := []string{audioAppsPath, audioSeriesPath, audioDeviceValuesPath, audioDeviceValuesPath,
				audioDeviceValuesPath, audioDeviceValuesPath, providersPath}
			for i := range wantPaths {
				wantPaths[i] = "/api/v2" + wantPaths[i]
			}
			wantQueries := []string{"per_page=500&search=com.example.podplayer",
				"per_page=500&search=Example+Morning+Show", "field=type&search=mobile", "field=os&search=ios",
				"field=make&search=apple", "field=connection&search=cellular", "dataType=Audio"}
			if strings.Join(got.paths, " ") != strings.Join(wantPaths, " ") ||
				strings.Join(got.queries, " ") != strings.Join(wantQueries, " ") {
				t.Errorf("reads:\n paths   %v\n queries %v", got.paths, got.queries)
			}
		})
	}
}

// With no Audio flag the dataset carries the type, the dates and every Audio
// provider, and no Audio key: each is left out, not sent empty.
func TestAudioOmitsUnsetKeys(t *testing.T) {
	srv, got := stub(t, providersAudio)

	ds := firstDataset(t, dryRunBody(t, audiencesCreateCommand(), srv, audioBase...))

	if keys := strings.Join(keysOf(ds), ","); keys != "end_date,signal_providers,start_date,type" {
		t.Errorf("keys = %s", keys)
	}
	if ds["type"] != "Audio" {
		t.Errorf("type = %v", ds["type"])
	}
	if len(got.paths) != 1 || got.queries[0] != "dataType=Audio" {
		t.Errorf("reads = %v %v, want the Audio provider catalog only", got.paths, got.queries)
	}
}

// --audio-feed takes the codes of 'reference audio feeds' only, before any
// request.
func TestAudioFeedMustBeACode(t *testing.T) {
	for _, value := range []string{"2", "podcast"} {
		t.Run(value, func(t *testing.T) {
			srv, got := stub(t, providersAudio)
			_, _, err := run(t, audiencesCreateCommand(), srv, with(audioBase, "--audio-feed", value)...)

			wantUsageErr(t, err)
			want := "--audio-feed " + value + " is not an audio format code. Use 1 (Music service), 3 (Podcast), " +
				"or 5 (Web radio), as 'intuizi reference audio feeds' lists them"
			if err.Error() != want {
				t.Errorf("err = %q\nwant  %q", err, want)
			}
			if len(got.paths) != 0 {
				t.Errorf("should cost no round trip, got %v", got.paths)
			}
		})
	}
}

// A repeated format code is sent once, in the order first given, as a number.
func TestAudioFeedsDeduped(t *testing.T) {
	srv, _ := stub(t, providersAudio)

	ds := firstDataset(t, dryRunBody(t, audiencesCreateCommand(), srv,
		with(audioBase, "--audio-feed", "3", "--audio-feed", "3", "--audio-feed", " 1")...))

	if raw := jsonOf(ds["audio_feeds"]); raw != "[3,1]" {
		t.Errorf("audio_feeds = %s", raw)
	}
}

// --app takes a name, looked up in the apps catalog on the largest page, and
// sends the bundle id the catalog returns.
func TestAudioAppResolves(t *testing.T) {
	srv, got := stubSeq(t, reply{body: audioPage(1, podPlayer)}, reply{body: providersAudio})

	ds := firstDataset(t, dryRunBody(t, audiencesCreateCommand(), srv, with(audioBase, "--app", "Example Pod Player")...))

	if raw := jsonOf(ds["audio_apps"]); raw != `["com.example.podplayer"]` {
		t.Errorf("audio_apps = %s", raw)
	}
	if got.paths[0] != "/api/v2"+audioAppsPath || got.queries[0] != "per_page=500&search=Example+Pod+Player" {
		t.Errorf("read %s?%s", got.paths[0], got.queries[0])
	}
}

// A row whose bundle id is the value typed wins at once, even on a page that
// holds only part of the matches: bundle ids are unique.
func TestAudioAppExactValueWinsOnAPartialPage(t *testing.T) {
	srv, _ := stubSeq(t, reply{body: audioPage(900, podPlayerPlus, podPlayer)}, reply{body: providersAudio})

	ds := firstDataset(t, dryRunBody(t, audiencesCreateCommand(), srv, with(audioBase, "--app", "com.example.podplayer")...))

	if raw := jsonOf(ds["audio_apps"]); raw != `["com.example.podplayer"]` {
		t.Errorf("audio_apps = %s", raw)
	}
}

// Several apps and no exact one, or an exact name on a page that holds only
// part of the matches, are refused with the rows listed.
func TestAudioAppAmbiguousNameIsRefused(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value string
		page  string
		want  string
	}{
		{"two rows", "pod player", audioPage(2, podPlayer, podPlayerPlus),
			"--app pod player: 2 Audio apps match it. Narrow the search, or pass the bundle id from the value column:"},
		{"an exact name on a partial page", "Example Pod Player", audioPage(900, podPlayer, podPlayerPlus),
			"--app Example Pod Player: 900 Audio apps match it, showing 2. Narrow the search, or pass the bundle id " +
				"from the value column:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, got := stubSeq(t, reply{body: tc.page}, reply{body: providersAudio})
			_, _, err := run(t, audiencesCreateCommand(), srv, with(audioBase, "--app", tc.value, "--dry-run")...)

			wantUsageErr(t, err, tc.want, "com.example.podplayer", "Example Pod Player",
				"com.example.podplayerplus", "Example Pod Player Plus")
			if len(got.paths) != 1 {
				t.Errorf("only the apps catalog should be read, got %v", got.paths)
			}
		})
	}
}

// No app matches: the error says where to look, and that an account without the
// dataset reads the catalog empty.
func TestAudioAppNoMatch(t *testing.T) {
	srv, _ := stub(t, audioPage(0))
	_, _, err := run(t, audiencesCreateCommand(), srv, with(audioBase, "--app", "nothing", "--dry-run")...)

	wantUsageErr(t, err)
	want := "--app nothing: no Audio app matches it. List them with 'intuizi reference audio apps --search <name>'. " +
		notEnabled
	if err.Error() != want {
		t.Errorf("err = %q\nwant  %q", err, want)
	}
}

// A bundle id of digits is a text key, never a number.
func TestAudioAppNumericIDStaysAString(t *testing.T) {
	srv, _ := stubSeq(t, reply{body: audioPage(1, audioRow("1234567890", "Example Radio"))},
		reply{body: providersAudio})

	ds := firstDataset(t, dryRunBody(t, audiencesCreateCommand(), srv, with(audioBase, "--app", "1234567890")...))

	if raw := jsonOf(ds["audio_apps"]); raw != `["1234567890"]` {
		t.Errorf("audio_apps = %s", raw)
	}
}

// --series takes a series key, or a name that exactly one row carries, ignoring
// case. A contains match alone is never taken.
func TestAudioSeriesResolvesExactly(t *testing.T) {
	t.Run("the exact name beside a longer twin", func(t *testing.T) {
		srv, got := stubSeq(t, reply{body: audioPage(2, morningShowXtr, morningShow)}, reply{body: providersAudio})

		ds := firstDataset(t, dryRunBody(t, audiencesCreateCommand(), srv,
			with(audioBase, "--series", "example morning show")...))

		if raw := jsonOf(ds["audio_series"]); raw != `["Example Morning Show"]` {
			t.Errorf("audio_series = %s", raw)
		}
		if got.paths[0] != "/api/v2"+audioSeriesPath || got.queries[0] != "per_page=500&search=example+morning+show" {
			t.Errorf("read %s?%s", got.paths[0], got.queries[0])
		}
	})

	for _, tc := range []struct {
		name  string
		value string
		page  string
		want  string
		rows  []string
	}{
		{"contains matches only", "Morning", audioPage(2, morningShow, morningShowXtr),
			"--series Morning: no podcast series has exactly this name. Pass a value from this list:",
			[]string{"Example Morning Show", "Example Morning Show Extra"}},
		{"two exact names", "example morning show",
			audioPage(2, morningShow, audioRow("EXAMPLE MORNING SHOW", "EXAMPLE MORNING SHOW")),
			"--series example morning show: 2 podcast series have this name. Pass the key from the value column:",
			[]string{"Example Morning Show", "EXAMPLE MORNING SHOW"}},
		{"nothing", "garden", audioPage(0),
			"--series garden: no podcast series matches it. List them with 'intuizi reference audio series " +
				"--search <name>'. " + notEnabled, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, _ := stubSeq(t, reply{body: tc.page}, reply{body: providersAudio})
			_, _, err := run(t, audiencesCreateCommand(), srv, with(audioBase, "--series", tc.value, "--dry-run")...)

			wantUsageErr(t, err, append([]string{tc.want}, tc.rows...)...)
		})
	}
}

// A device value is matched ignoring case and sent as the catalog stores it.
func TestAudioDeviceValueTakesTheCatalogSpelling(t *testing.T) {
	srv, got := stubSeq(t, reply{body: audioValues("iOS")}, reply{body: audioValues("iOS")},
		reply{body: providersAudio})

	// Two spellings of one value: each is looked up, and the value is sent once.
	ds := firstDataset(t, dryRunBody(t, audiencesCreateCommand(), srv,
		with(audioBase, "--device-os", "ios", "--device-os", "IOS")...))

	if raw := jsonOf(ds["audio_device_oses"]); raw != `["iOS"]` {
		t.Errorf("audio_device_oses = %s", raw)
	}
	if got.paths[0] != "/api/v2"+audioDeviceValuesPath || got.queries[0] != "field=os&search=ios" {
		t.Errorf("read %s?%s", got.paths[0], got.queries[0])
	}
	if raw := jsonOf(ds["device_oses"]); raw != "null" {
		t.Errorf("the SKUs key must stay out of an Audio dataset: device_oses = %s", raw)
	}

	for _, tc := range []struct {
		name  string
		flag  string
		value string
		reply string
		want  string
	}{
		{"not in the rows", "--device-os", "io", audioValues("iOS"),
			"--device-os io: not a value of the Audio catalog. List them with " +
				"'intuizi reference audio device-values --field os'"},
		{"an empty catalog", "--connection-type", "cellular", audioValues(),
			"--connection-type cellular: no Audio connection type value matches it. List them with " +
				"'intuizi reference audio device-values --field connection'. " + notEnabled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, _ := stubSeq(t, reply{body: tc.reply}, reply{body: providersAudio})
			_, _, err := run(t, audiencesCreateCommand(), srv, with(audioBase, tc.flag, tc.value, "--dry-run")...)

			wantUsageErr(t, err)
			if err.Error() != tc.want {
				t.Errorf("err = %q\nwant  %q", err, tc.want)
			}
		})
	}
}

// Each flag an Audio dataset does not read, and each malformed Audio value, is a
// usage error before anything is read, with no token too.
func TestAudioRefusals(t *testing.T) {
	type row struct {
		name string
		args []string
		want string
	}
	rows := []row{
		{"city", []string{"--country", "USA", "--city", "Austin"},
			"--city does not apply to --type Audio: it reads --country, --state, and --zipcode only"},
		{"brand", []string{"--brand", "dove"}, "--brand applies to --type POI and SKUs, not Audio"},
		{"brand-all", []string{"--brand-all", "coffee"}, "--brand-all applies to --type POI and SKUs, not Audio"},
		{"category", []string{"--category", "garden"},
			"--category applies to AffinityTransactions, Apps, POI, SKUs, WebDomain, not Audio"},
		{"filter", []string{"--filter", "strict_gps"}, "--filter applies to --type POI, not Audio"},
		{"no-filters", []string{"--no-filters"}, "--no-filters applies to --type POI, not Audio"},
		{"frequency", []string{"--frequency"}, "--frequency applies to --type POI, Apps and WebDomain, not Audio"},
		{"audio-feed 2", []string{"--audio-feed", "2"}, "--audio-feed 2 is not an audio format code. Use 1 " +
			"(Music service), 3 (Podcast), or 5 (Web radio), as 'intuizi reference audio feeds' lists them"},
		{"audio-feed podcast", []string{"--audio-feed", "podcast"}, "--audio-feed podcast is not an audio format " +
			"code. Use 1 (Music service), 3 (Podcast), or 5 (Web radio), as 'intuizi reference audio feeds' lists them"},
	}
	for _, f := range connectivityFlags {
		value := "home"
		if f == "min-days" {
			value = "3"
		}
		rows = append(rows, row{f, []string{"--" + f, value}, "--" + f + " applies to --type Connectivity, not Audio"})
	}
	for _, f := range []string{"merchant", "match-strictness", "device-model"} {
		value := "x"
		if f == "match-strictness" {
			value = "3"
		}
		rows = append(rows, row{f, []string{"--" + f, value}, "--" + f + " applies to --type SKUs, not Audio"})
	}
	for _, f := range skusSpendFlags {
		rows = append(rows, row{f.flag, []string{"--" + f.flag, skusSpendValue[f.flag]},
			"--" + f.flag + " applies to --type SKUs, not Audio"})
	}
	// An unset shell variable must not post an audience of every audio device.
	for _, f := range []string{"app", "series", "title-contains", "connection-type", "device-type", "device-os",
		"device-make"} {
		rows = append(rows, row{"empty " + f, []string{"--" + f, " "}, "--" + f + " cannot be empty"})
	}

	for _, tc := range audioCommands {
		for _, r := range rows {
			t.Run(tc.name+" "+r.name, func(t *testing.T) {
				err := runLoggedOut(t, tc.cmd(), with(audioBase, r.args...)...)
				wantUsageErr(t, err)
				if err.Error() != r.want {
					t.Errorf("err = %q\nwant  %q", err, r.want)
				}
			})
		}
	}

	// Network switching is a create flag only.
	err := runLoggedOut(t, audiencesCreateCommand(), with(audioBase, "--switch-from", "2026-09", "--switch-to", "2026-10")...)
	wantUsageErr(t, err)
	if err.Error() != errSwitchingType {
		t.Errorf("err = %q\nwant  %q", err, errSwitchingType)
	}
}

// The five Audio flags are refused on every other type, SKUs included, and the
// three device flags it shares with SKUs on every type but those two.
func TestOtherTypesRefuseAudioFlags(t *testing.T) {
	poi := []string{"--type", "poi", "--name", "x", "--start-date", "2026-11-01", "--end-date", "2026-11-30",
		"--country", "USA"}
	values := map[string]string{"audio-feed": "3", "app": "com.example.podplayer", "series": "Example Morning Show",
		"title-contains": "garden", "connection-type": "cellular"}
	for _, typ := range []struct {
		name string
		args []string
	}{
		{"POI", poi},
		{"Apps", swap(poi, "--type", "apps")},
		{"SKUs", with(swap(poi, "--type", "skus"), "--brand", "dove")},
	} {
		for _, f := range audioFlags {
			t.Run(typ.name+" --"+f, func(t *testing.T) {
				err := runLoggedOut(t, audiencesCreateCommand(), with(typ.args, "--"+f, values[f])...)
				wantUsageErr(t, err)
				if want := "--" + f + " applies to --type Audio, not " + typ.name; err.Error() != want {
					t.Errorf("err = %q\nwant  %q", err, want)
				}
			})
		}
	}

	err := runLoggedOut(t, audiencesCreateCommand(), with(poi, "--device-os", "ios")...)
	wantUsageErr(t, err)
	if want := "--device-os applies to --type SKUs and Audio, not POI"; err.Error() != want {
		t.Errorf("err = %q\nwant  %q", err, want)
	}
}

// A --file body carries its own Audio keys, so each Audio flag is refused next
// to it rather than dropped while the file is posted.
func TestAudioFlagsAreBodyFlags(t *testing.T) {
	for _, f := range audioFlags {
		if !slices.Contains(audienceFields, f) {
			t.Errorf("--%s is not in audienceFields", f)
		}
	}
	for _, tc := range append(audioCommands, struct {
		name string
		cmd  func() *cobra.Command
	}{"quote", audiencesQuoteCommand}) {
		for _, f := range audioFlags {
			t.Run(tc.name+" --"+f, func(t *testing.T) {
				srv, got := stub(t, created)

				_, _, err := run(t, tc.cmd(), srv, "--file",
					payloadFile(t, `{"name":"x","datasets":[{"type":"Audio"}]}`), "--"+f, "3")

				wantUsageErr(t, err, "--file", "--"+f)
				if len(got.paths) != 0 {
					t.Errorf("should cost no round trip, got %v", got.paths)
				}
			})
		}
	}
}

// Without --provider every provider of the Audio catalog is sent, and a
// --provider outside it is refused.
func TestAudioDefaultsToEveryAudioProvider(t *testing.T) {
	two := `{"status":"success","code":200,"message":"ok","data":[` +
		`{"value":"` + audioBID + `","text":"Example A"},{"value":"fedcba9876543210fedcba9876543210","text":"Example B"}]}`
	srv, got := stub(t, two)

	ds := firstDataset(t, dryRunBody(t, audiencesCreateCommand(), srv, audioBase...))

	if raw := jsonOf(ds["signal_providers"]); raw != `["`+audioBID+`","fedcba9876543210fedcba9876543210"]` {
		t.Errorf("signal_providers = %s", raw)
	}
	if got.queries[0] != "dataType=Audio" {
		t.Errorf("provider read query = %q", got.queries[0])
	}

	_, _, err := run(t, audiencesCreateCommand(), srv, with(audioBase, "--provider", "BID999", "--dry-run")...)
	wantUsageErr(t, err, "--provider BID999 is not a signal provider for Audio", audioBID)
}

// An account with no Audio provider fails on the provider read with the text
// every type gets, exit 1, and posts nothing.
func TestAudioWithNoProviderAvailableIsAnError(t *testing.T) {
	srv, got := stub(t, `{"status":"success","code":200,"message":"ok","data":[]}`)

	_, _, err := run(t, audiencesCreateCommand(), srv, audioBase...)

	if err == nil || err.Error() != `no signal providers for dataset type "Audio"` {
		t.Fatalf("err = %v", err)
	}
	if exitCode(err, nil, true) != 1 {
		t.Errorf("exit code = %d, want 1", exitCode(err, nil, true))
	}
	if len(got.paths) != 1 || len(got.bodies) != 1 || got.bodies[0] != "" {
		t.Errorf("only the provider read should be sent: %v %q", got.paths, got.bodies)
	}
}

// sentAudio decodes the dataset of the body a create posted, the last request.
func sentAudio(t *testing.T, got *capture) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal([]byte(got.bodies[len(got.bodies)-1]), &body); err != nil {
		t.Fatalf("the posted body is not JSON: %v", err)
	}
	return firstDataset(t, body)
}

// A series with a format other than podcast is sent as given: the rule is the
// API's, and its message is printed as it arrives, exit 1.
func TestAudioPodcastRuleIsTheAPIs(t *testing.T) {
	const podcastOnly = "Audio: Series and Title contains apply to podcast only. Set Audio Format to Podcast or leave it empty."
	srv, got := stubSeq(t, reply{body: audioPage(1, morningShow)}, reply{body: providersAudio},
		audioValidation("datasets.0.audio_feeds", podcastOnly))

	_, _, err := run(t, audiencesCreateCommand(), srv,
		with(audioBase, "--series", "Example Morning Show", "--audio-feed", "1")...)

	var apiErr *api.Error
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 422 {
		t.Fatalf("err = %v, want the API's 422", err)
	}
	if !strings.Contains(err.Error(), "datasets.0.audio_feeds: "+podcastOnly) {
		t.Errorf("err = %q", err)
	}
	if exitCode(err, nil, true) != 1 {
		t.Errorf("exit code = %d, want 1", exitCode(err, nil, true))
	}
	ds := sentAudio(t, got)
	if jsonOf(ds["audio_series"]) != `["Example Morning Show"]` || jsonOf(ds["audio_feeds"]) != "[1]" {
		t.Errorf("posted dataset = %s", jsonOf(ds))
	}
}

// The title text is sent as typed: the API judges it and its message is printed.
func TestAudioTitleSentAsTyped(t *testing.T) {
	const titleRefused = "Audio: Title contains takes 2 to 40 letters, digits, and spaces."
	srv, got := stubSeq(t, reply{body: providersAudio}, audioValidation("datasets.0.audio_title_contains", titleRefused))

	_, _, err := run(t, audiencesCreateCommand(), srv, with(audioBase, "--title-contains", "garden's!")...)

	if err == nil || !strings.Contains(err.Error(), "datasets.0.audio_title_contains: "+titleRefused) {
		t.Errorf("err = %v", err)
	}
	if raw := jsonOf(sentAudio(t, got)["audio_title_contains"]); raw != `"garden's!"` {
		t.Errorf("audio_title_contains = %s", raw)
	}
}

// An account without the Audio dataset gets the API's 422 on the type,
// printed unchanged, exit 1.
func TestAudioCustomer422IsPrintedAsIs(t *testing.T) {
	const refused = "The Audio dataset type is not enabled for your account. Contact your Account Manager to enable it."
	srv, got := stubSeq(t, audioValidation("datasets.0.type", refused))

	_, _, err := run(t, audiencesCreateCommand(), srv, "--file", "../examples/audience-audio.json")

	if err == nil || err.Error() != "Validation error. (422): datasets.0.type: "+refused {
		t.Fatalf("err = %v", err)
	}
	if exitCode(err, nil, true) != 1 {
		t.Errorf("exit code = %d, want 1", exitCode(err, nil, true))
	}
	if len(got.paths) != 1 || got.paths[0] != "/api/v2/analyses/audiences/create" {
		t.Errorf("paths = %v", got.paths)
	}
}

// create posts to Create Audience and estimate to Estimate Audience Size.
func TestAudioSendsToCreateAndEstimate(t *testing.T) {
	for _, tc := range []struct {
		name  string
		cmd   func() *cobra.Command
		reply reply
		path  string
	}{
		{"create", audiencesCreateCommand, reply{body: created}, "/api/v2/analyses/audiences/create"},
		{"estimate", estimateCreateCommand, createdEstimate, estimateCreatePath},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, got := stubSeq(t, reply{body: providersAudio}, tc.reply)

			if _, _, err := run(t, tc.cmd(), srv, with(audioBase, "--audio-feed", "3")...); err != nil {
				t.Fatalf("execute: %v", err)
			}
			if len(got.paths) != 2 || got.paths[1] != tc.path {
				t.Fatalf("paths = %v, want the provider read then %s", got.paths, tc.path)
			}
			if raw := jsonOf(sentAudio(t, got)); raw != `{"audio_feeds":[3],"end_date":"2026-11-30",`+
				`"signal_providers":["`+audioBID+`"],"start_date":"2026-11-01","type":"Audio"}` {
				t.Errorf("posted dataset = %s", raw)
			}
		})
	}
}

// The help names the type, its flags, and that its estimate goes to a worker.
func TestAudioHelp(t *testing.T) {
	create := strings.Join(strings.Fields(audiencesCreateCommand().Long), " ")
	for _, want := range []string{
		"--type audio", "audio ad requests", "available on request", "--audio-feed", "--app", "--series",
		"--title-contains", "--connection-type", "podcast", "--city is refused",
		"'intuizi reference audio apps --search <name>'",
		"every type except Cohorts, AffinityTransactions, ProfileAttributes, SKUs, and Audio",
	} {
		if !strings.Contains(create, want) {
			t.Errorf("audiences create --help omits %q", want)
		}
	}
	estimate := strings.Join(strings.Fields(estimateCreateCommand().Long), " ")
	if !strings.Contains(estimate, "An Audio estimate is answered by a worker: it comes back pending.") {
		t.Error("audiences estimate create --help omits the Audio estimate")
	}
	if group := strings.Join(strings.Fields(audiencesEstimateCommand().Long), " "); !strings.Contains(group,
		"An Audio estimate is answered by a worker: it comes back pending.") {
		t.Error("audiences estimate --help omits the Audio estimate")
	}
	if usage := audiencesCreateCommand().Flags().Lookup("type").Usage; !strings.Contains(usage, "skus, or audio") {
		t.Errorf("--type help = %q", usage)
	}
	cmd := audiencesCreateCommand()
	for _, f := range []string{"device-type", "device-os", "device-make"} {
		usage := strings.Join(strings.Fields(cmd.Flags().Lookup(f).Usage), " ")
		if !strings.Contains(usage, "SKUs: ") || !strings.Contains(usage, "Audio: ") ||
			!strings.Contains(usage, "'reference audio device-values --field") {
			t.Errorf("--%s help = %q", f, usage)
		}
	}
	if usage := cmd.Flags().Lookup("device-model").Usage; !strings.HasPrefix(usage, "SKUs only:") {
		t.Errorf("--device-model help = %q", usage)
	}
}

// The four audio reads: feeds flat, apps and series paged and searched,
// device-values needs --field, one of four.
func TestReferenceAudioCatalogs(t *testing.T) {
	for _, tc := range []struct {
		item  string
		args  []string
		reply string
		path  string
		query string
	}{
		{"feeds", nil, `{"status":"success","code":200,"data":[{"value":3,"text":"Podcast"}]}`, audioFeedsPath, ""},
		{"apps", []string{"--search", "pod", "--per-page", "5"}, audioPage(1, podPlayer), audioAppsPath,
			"per_page=5&search=pod"},
		{"series", []string{"--search", "morning", "--page", "2"}, audioPage(1, morningShow), audioSeriesPath,
			"page=2&search=morning"},
		{"device-values", []string{"--field", "OS", "--search", "io"}, audioValues("iOS"), audioDeviceValuesPath,
			"field=os&search=io"},
	} {
		t.Run(tc.item, func(t *testing.T) {
			srv, got := stub(t, tc.reply)
			out, _, err := run(t, findEndpoint(t, "audio", tc.item).command("audio"), srv, tc.args...)
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if len(got.paths) != 1 || got.paths[0] != "/api/v2"+tc.path || got.queries[0] != tc.query {
				t.Errorf("read %v ? %v, want %s ? %s", got.paths, got.queries, tc.path, tc.query)
			}
			if !strings.Contains(out, "value") || !strings.Contains(out, "text") {
				t.Errorf("table should show the value and text columns:\n%s", out)
			}
		})
	}

	for _, item := range []string{"feeds", "device-values"} {
		if findEndpoint(t, "audio", item).command("audio").Flags().Lookup("page") != nil {
			t.Errorf("audio %s is one flat list: it takes no --page", item)
		}
	}

	srv, got := stub(t, audioValues("iOS"))
	_, _, err := run(t, findEndpoint(t, "audio", "device-values").command("audio"), srv)
	if err == nil || !strings.Contains(err.Error(), "field") {
		t.Errorf("device-values without --field: err = %v", err)
	}
	_, _, err = run(t, findEndpoint(t, "audio", "device-values").command("audio"), srv, "--field", "model")
	wantUsageErr(t, err, "unknown --field model", "type, os, make, connection")
	if len(got.paths) != 0 {
		t.Errorf("a missing or unknown field should cost no round trip, got %v", got.paths)
	}

	empty := findEndpoint(t, "audio", "apps").empty
	if !strings.Contains(empty, "without the Audio dataset reads nothing") {
		t.Errorf("audio apps empty note = %q", empty)
	}
	if help := findEndpoint(t, "audio", "apps").command("audio").Flags().Lookup("search").Usage; !strings.Contains(help,
		"bundle id") {
		t.Errorf("audio apps --search help = %q", help)
	}
}
