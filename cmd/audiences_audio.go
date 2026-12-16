package cmd

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/intuizi/intuizi-cli/internal/api"
	"github.com/intuizi/intuizi-cli/internal/output"
)

// The Audio dataset: the devices that received audio ad requests in music
// services, podcasts, and web radio. Contracts: the Audio keys of Create
// Audience and the reads under reference/audio in API v2 (intuizi-console).
// The CLI checks the shape of the flags and turns names into catalog keys.
// The API owns every rule of the dataset, and its messages are printed as
// they arrive.

// The four catalogs an Audio dataset names values from. feeds is a flat list
// from the API's config, apps and series are paged and searched by name, and
// device-values answers one field at a time.
const (
	audioFeedsPath        = referencePrefix + "audio/feeds"
	audioAppsPath         = referencePrefix + "audio/apps"
	audioSeriesPath       = referencePrefix + "audio/series"
	audioDeviceValuesPath = referencePrefix + "audio/device-values"
)

// audioFeedCodes are the audio format codes --audio-feed takes: 1 Music
// service, 3 Podcast, 5 Web radio. The shell completes them, and any other
// value is refused before anything is sent.
var audioFeedCodes = []string{"1", "3", "5"}

// audioFlags are the flags only an Audio dataset reads: refused on any other
// type and next to --file (audienceFields takes them from here). The three
// device flags Audio shares with SKUs stay in skusFlags.
var audioFlags = []string{"audio-feed", "app", "series", "title-contains", "connection-type"}

// audioSharedDeviceFlags are the SKUs device flags an Audio dataset reads too,
// from its own catalog and into its own keys.
var audioSharedDeviceFlags = map[string]bool{"device-type": true, "device-os": true, "device-make": true}

// audioDevice is one device or connection flag of an Audio dataset: the flag,
// the device-values field it reads, and its noun in messages.
type audioDevice struct {
	flag  string
	field string
	help  string
}

var audioDeviceFlags = []audioDevice{
	{"device-type", "type", "device type"},
	{"device-os", "os", "OS"},
	{"device-make", "make", "device make"},
	{"connection-type", "connection", "connection type"},
}

// audioNotEnabled ends every "nothing matches" refusal: an account without the
// dataset reads every Audio catalog empty, so no match can mean either.
const audioNotEnabled = "If that lists nothing at all, the Audio dataset is not enabled for this account: " +
	"'intuizi reference common dataset-types' lists the types it has"

// audioSpec is what the Audio flags ask for, checked before any key is looked
// up.
type audioSpec struct {
	feeds []int
}

// audioOptions checks the Audio flags. On any other type they are refused, as
// the SKUs flags are outside SKUs. On Audio --city is refused, since the
// dataset reads countries, states, and ZIP codes only, and so are an empty
// value and a format code outside audioFeedCodes. Nothing here needs a token.
func (r *audienceRequest) audioOptions(dsType string, changed func(string) bool) (audioSpec, error) {
	if dsType != "Audio" {
		for _, f := range audioFlags {
			if changed(f) {
				return audioSpec{}, usageErr("--" + f + " applies to --type Audio, not " + dsType)
			}
		}
		return audioSpec{}, nil
	}

	if changed("city") {
		return audioSpec{}, usageErr("--city does not apply to --type Audio: it reads --country, --state, and " +
			"--zipcode only")
	}
	// An empty value would otherwise drop out, and an unset shell variable
	// would post an audience of every audio device.
	for _, v := range []struct {
		flag   string
		values []string
	}{{"app", r.apps}, {"series", r.series}} {
		if err := nonEmpty(v.flag, v.values...); err != nil {
			return audioSpec{}, err
		}
	}
	if changed("title-contains") {
		if err := nonEmpty("title-contains", r.titleContains); err != nil {
			return audioSpec{}, err
		}
	}
	for _, d := range audioDeviceFlags {
		if err := nonEmpty(d.flag, r.audioDeviceValues(d)...); err != nil {
			return audioSpec{}, err
		}
	}

	feeds := make([]int, 0, len(r.audioFeeds))
	for _, v := range r.audioFeeds {
		code := strings.TrimSpace(v)
		if !slices.Contains(audioFeedCodes, code) {
			return audioSpec{}, usageErr("--audio-feed " + v + " is not an audio format code. Use 1 (Music " +
				"service), 3 (Podcast), or 5 (Web radio), as 'intuizi reference audio feeds' lists them")
		}
		n, _ := strconv.Atoi(code)
		// The API refuses a code named twice.
		if !slices.Contains(feeds, n) {
			feeds = append(feeds, n)
		}
	}
	return audioSpec{feeds: feeds}, nil
}

// audioDeviceValues is what one Audio device flag was given: the shared SKUs
// device flags keep theirs in r.devices, --connection-type in r.connections.
func (r *audienceRequest) audioDeviceValues(d audioDevice) []string {
	if d.flag == "connection-type" {
		return r.connections
	}
	return *r.devices[d.flag]
}

// audioSearch is the query of a name lookup in the apps or series catalog: the
// search, on the largest page.
func audioSearch(search string) url.Values {
	query := url.Values{}
	query.Set("per_page", strconv.Itoa(maxSearchPage))
	query.Set("search", search)
	return query
}

// exactAudioKey returns the key of a row whose value is the value as typed,
// or else trimmed: catalog keys are stored as the data sends them, so a key
// may carry a space at either end.
func exactAudioKey(items []output.Record, value string) (string, bool) {
	for _, want := range []string{value, strings.TrimSpace(value)} {
		for _, it := range items {
			if key, ok := it["value"].(string); ok && key != "" && key == want {
				return key, true
			}
		}
	}
	return "", false
}

// audioKey reads the key of a row the lookup took.
func audioKey(r output.Record, path string) (string, error) {
	key, ok := r["value"].(string)
	if !ok || key == "" {
		return "", fmt.Errorf("a row from %s carries no key in its value", path)
	}
	return key, nil
}

// listAudioRows appends one line per row, its key and its name.
func listAudioRows(b *strings.Builder, items []output.Record, path string) {
	for _, it := range items {
		fmt.Fprintf(b, "\n  %-30v %v", catalogID(it, path), catalogLabel(it))
	}
}

// resolveAudioApp finds the bundle id an --app value names. A row whose bundle
// id is the value wins at once: bundle ids are unique, so no later page can
// hold a twin. Otherwise one match, or exactly one row named with the value
// (ignoring case), is taken, but only when every match came back. The bundle
// id is always sent as text, digits included.
func resolveAudioApp(ctx context.Context, c *api.Client, value string) (string, error) {
	want := strings.TrimSpace(value)
	items, pg, err := api.ReadList[output.Record](ctx, c, audioAppsPath, audioSearch(want))
	if err != nil {
		return "", err
	}
	if key, ok := exactAudioKey(items, value); ok {
		return key, nil
	}

	partial := pg != nil && pg.Total > len(items)
	switch {
	case len(items) == 0:
		return "", usageErr(fmt.Sprintf("--app %s: no Audio app matches it. List them with 'intuizi reference "+
			"audio apps --search <name>'. %s", value, audioNotEnabled))
	case len(items) == 1 && !partial:
		return audioKey(items[0], audioAppsPath)
	}
	if exact := exactMatches(items, want, audioAppsPath); len(exact) == 1 && !partial {
		return audioKey(exact[0], audioAppsPath)
	}

	var b strings.Builder
	if partial {
		fmt.Fprintf(&b, "--app %s: %d Audio apps match it, showing %d.", value, pg.Total, len(items))
	} else {
		fmt.Fprintf(&b, "--app %s: %d Audio apps match it.", value, len(items))
	}
	b.WriteString(" Narrow the search, or pass the bundle id from the value column:")
	listAudioRows(&b, items, audioAppsPath)
	return "", usageErr(b.String())
}

// resolveAudioSeries finds the series key a --series value names: a row whose
// key is the value, or exactly one row named with the value, ignoring case. A
// contains match alone is never taken, since a series name is often part of
// another's. The search lists the names that start with it first, the most
// devices first among them, so a row named exactly with it is on the first
// page unless more than a page of names start with it.
func resolveAudioSeries(ctx context.Context, c *api.Client, value string) (string, error) {
	want := strings.TrimSpace(value)
	items, _, err := api.ReadList[output.Record](ctx, c, audioSeriesPath, audioSearch(want))
	if err != nil {
		return "", err
	}
	if key, ok := exactAudioKey(items, value); ok {
		return key, nil
	}

	exact := exactMatches(items, want, audioSeriesPath)
	var b strings.Builder
	switch {
	case len(exact) == 1:
		return audioKey(exact[0], audioSeriesPath)
	case len(items) == 0:
		return "", usageErr(fmt.Sprintf("--series %s: no podcast series matches it. List them with 'intuizi "+
			"reference audio series --search <name>'. %s", value, audioNotEnabled))
	case len(exact) == 0:
		fmt.Fprintf(&b, "--series %s: no podcast series has exactly this name. Pass a value from this list:", value)
		listAudioRows(&b, items, audioSeriesPath)
	default:
		fmt.Fprintf(&b, "--series %s: %d podcast series have this name. Pass the key from the value column:",
			value, len(exact))
		listAudioRows(&b, exact, audioSeriesPath)
	}
	return "", usageErr(b.String())
}

// resolveAudioDevices sends each value of one device or connection flag as the
// Audio catalog stores it: the API matches exactly, the CLI ignoring case. A
// value the catalog does not hold is a usage error naming it. Each value is
// sent once: the API refuses a repeat. audioOptions has already refused an
// empty value.
func resolveAudioDevices(ctx context.Context, c *api.Client, d audioDevice, values []string) ([]string, error) {
	out := []string{}
	for _, v := range values {
		want := strings.TrimSpace(v)
		query := url.Values{}
		query.Set("field", d.field)
		query.Set("search", want)
		items, _, err := api.ReadList[output.Record](ctx, c, audioDeviceValuesPath, query)
		if err != nil {
			return nil, err
		}
		found := ""
		for _, it := range items {
			if s, ok := it["value"].(string); ok && strings.EqualFold(s, want) {
				found = s
				break
			}
		}
		if found == "" {
			lookup := "'intuizi reference audio device-values --field " + d.field + "'"
			if len(items) == 0 {
				return nil, usageErr(fmt.Sprintf("--%s %s: no Audio %s value matches it. List them with %s. %s",
					d.flag, v, d.help, lookup, audioNotEnabled))
			}
			return nil, usageErr(fmt.Sprintf("--%s %s: not a value of the Audio catalog. List them with %s",
				d.flag, v, lookup))
		}
		out = append(out, found)
	}
	return dedupe(out), nil
}

// resolveAudio looks up every Audio name the flags gave and fills the dataset:
// the apps, then the series, then the four device and connection fields, in
// the order given, each key once.
func (r *audienceRequest) resolveAudio(ctx context.Context, c *api.Client, ds *audienceDataset, spec audioSpec) error {
	apps := make([]string, 0, len(r.apps))
	for _, v := range r.apps {
		key, err := resolveAudioApp(ctx, c, v)
		if err != nil {
			return err
		}
		apps = append(apps, key)
	}
	series := make([]string, 0, len(r.series))
	for _, v := range r.series {
		key, err := resolveAudioSeries(ctx, c, v)
		if err != nil {
			return err
		}
		series = append(series, key)
	}
	ds.AudioApps = dedupe(apps)
	ds.AudioSeries = dedupe(series)
	for _, d := range audioDeviceFlags {
		values, err := resolveAudioDevices(ctx, c, d, r.audioDeviceValues(d))
		if err != nil {
			return err
		}
		switch d.field {
		case "type":
			ds.AudioDeviceTypes = values
		case "os":
			ds.AudioDeviceOSes = values
		case "make":
			ds.AudioDeviceMakes = values
		case "connection":
			ds.AudioConnectionTypes = values
		}
	}
	ds.AudioFeeds = spec.feeds
	ds.AudioTitleContains = r.titleContains
	return nil
}
