package pluginbundle

import (
	"strings"
	"testing"
)

func TestTranslations(t *testing.T) {
	for name, tc := range map[string]struct {
		lang string
		text ManifestText
		want string // part of the error, "" when it is fine
	}{
		"both":              {"zh", ManifestText{Name: "显卡", Description: "一行\n\n又一行"}, ""},
		"only a name":       {"pt-BR", ManifestText{Name: strings.Repeat("名", 60)}, ""},
		"nothing":           {"zh", ManifestText{}, "neither name nor description"},
		"blank":             {"zh", ManifestText{Name: " "}, "zh.name is blank"},
		"long name":         {"zh", ManifestText{Name: strings.Repeat("名", 61)}, "61 characters"},
		"long description":  {"zh", ManifestText{Description: strings.Repeat("a", 4001)}, "4001 characters"},
		"name of two lines": {"zh", ManifestText{Name: "a\nb"}, "zh.name has invisible"},
		"turned direction":  {"zh", ManifestText{Description: "a\u202eb"}, "zh.description has invisible"},
		"no language":       {"Chinese!", ManifestText{Name: "a"}, "not a language code"},
	} {
		t.Run(name, func(t *testing.T) {
			m := Manifest{Translations: map[string]ManifestText{tc.lang: tc.text}}
			var got []string
			for _, err := range m.validateTranslations() {
				got = append(got, err.Error())
			}
			if tc.want == "" && got != nil || tc.want != "" && (len(got) != 1 || !strings.Contains(got[0], tc.want)) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
