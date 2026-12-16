package cmd

import (
	"strings"
	"testing"
)

// Completion offers the same set the flag is validated against; a value that
// completes but then fails validation is worse than no completion.
func TestFlagCompletionMatchesValidation(t *testing.T) {
	for _, tc := range []struct {
		flag string
		args []string
		want []string
	}{
		{"file-format", []string{"cohorts", "create"}, cohortFileFormats},
		{"identifier-type", []string{"cohorts", "create"}, identifierTypes},
		{"file-format", []string{"cohorts", "preview"}, previewFileFormats},
		{"frequency", []string{"schedules", "create"}, sortedKeys(scheduleFrequencies)},
		{"purpose", []string{"uploads", "reserve"}, uploadPurposes},
		{"purpose", []string{"uploads", "put"}, uploadPurposes},
		{"type", []string{"audiences", "create"}, flagTypes()},
		{"filter", []string{"audiences", "create"}, poiFilters},
		{"filter", []string{"audiences", "estimate", "create"}, poiFilters},
		{"network-kind", []string{"audiences", "create"}, networkKinds},
		{"network-kind", []string{"audiences", "estimate", "create"}, networkKinds},
		{"technology", []string{"audiences", "create"}, connectivityTechnologies},
		{"switch-network", []string{"audiences", "create"}, networkKinds},
		{"match-strictness", []string{"audiences", "create"}, matchStrictnessLevels},
		{"match-strictness", []string{"audiences", "estimate", "create"}, matchStrictnessLevels},
		{"audio-feed", []string{"audiences", "create"}, audioFeedCodes},
		{"audio-feed", []string{"audiences", "estimate", "create"}, audioFeedCodes},
		{"signal", []string{"audiences", "lookalike", "create"}, sortedKeys(lookalikeSignals)},
		{"kind", []string{"reference", "connectivity", "networks"}, networkKinds},
	} {
		t.Run(strings.Join(append(tc.args, tc.flag), " "), func(t *testing.T) {
			args := append(append([]string{"__complete"}, tc.args...), "--"+tc.flag, "")
			res := rootRun(t, args...)
			for _, want := range tc.want {
				if !strings.Contains(res.stdout, want+"\n") {
					t.Errorf("completion omits %q:\n%s", want, res.stdout)
				}
			}
			// NoFileComp, or the shell falls back to listing files.
			if !strings.Contains(res.stdout, ":4") {
				t.Errorf("missing ShellCompDirectiveNoFileComp:\n%s", res.stdout)
			}
		})
	}
}
