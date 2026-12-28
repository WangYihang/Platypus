package pluginbundle

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const (
	maxTranslations          = 20
	maxTranslatedName        = 60
	maxTranslatedDescription = 4000
	maxName                  = 60
	maxAuthor                = 100
	maxDescription           = 8000
)

// languageRegexp matches a language code such as zh or pt-BR. Which languages
// are shown is up to the web UI and the website: an agent does not have to
// know a language to accept a plugin.
var languageRegexp = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z0-9]{2,8})?$`)

// CheckTexts refuses what an administrator reads before an install, if it shows
// as something else than it is, or is too long. It is for signing and
// installing; Validate leaves it out: a plugin that is installed has to go on.
func (m *Manifest) CheckTexts() error {
	errs := []error{CheckTexts(m.Name, m.Author.Name, m.Description, nil)}
	for _, s := range m.CapabilityScopes() {
		for _, text := range slices.Concat(s.Paths, s.Commands, s.Hosts) {
			errs = append(errs, checkText(s.Family, text, MaxManifestBytes, "")...)
		}
	}
	return errors.Join(errs...)
}

// CheckTexts is for an entry of the index, whose translations no Validate has
// seen.
func CheckTexts(name, author, description string, translations map[string]ManifestText) error {
	return errors.Join(slices.Concat(
		checkText("name", name, maxName, ""),
		checkText("author", author, maxAuthor, ""),
		checkText("description", description, maxDescription, "\n\r\t"),
		checkTranslations(translations),
	)...)
}

func checkTranslations(all map[string]ManifestText) []error {
	var errs []error
	if len(all) > maxTranslations {
		errs = append(errs, fmt.Errorf("translations: %d languages, at most %d are allowed", len(all), maxTranslations))
	}
	for lang, text := range all {
		if !languageRegexp.MatchString(lang) {
			errs = append(errs, fmt.Errorf("translations: %q is not a language code such as zh", lang))
			continue
		}
		where := "translations." + lang
		if text == (ManifestText{}) {
			errs = append(errs, fmt.Errorf("%s has neither name nor description", where))
		}
		errs = append(errs, checkText(where+".name", text.Name, maxTranslatedName, "")...)
		errs = append(errs, checkText(where+".description", text.Description, maxTranslatedDescription, "\n\t")...)
	}
	return errs
}

// checkText refuses what shows as something else than it is: text of
// blanks, control characters but those in allowed, and the invisible ones that
// turn the direction of writing. "" is a text that is not there.
func checkText(where, text string, limit int, allowed string) []error {
	var errs []error
	if text != "" && strings.TrimSpace(text) == "" {
		errs = append(errs, fmt.Errorf("%s is blank", where))
	}
	if n := utf8.RuneCountInString(text); n > limit {
		errs = append(errs, fmt.Errorf("%s has %d characters, at most %d are allowed", where, n, limit))
	}
	if strings.ContainsFunc(text, func(r rune) bool {
		return unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) && !strings.ContainsRune(allowed, r)
	}) {
		errs = append(errs, fmt.Errorf("%s has invisible characters", where))
	}
	return errs
}

// TextsToProto and TextsFromProto turn translations into those of
// PluginInfo and back.
func TextsToProto(in map[string]ManifestText) map[string]*v2pb.PluginText {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]*v2pb.PluginText, len(in))
	for lang, text := range in {
		out[lang] = &v2pb.PluginText{Name: text.Name, Description: text.Description}
	}
	return out
}

func TextsFromProto(in map[string]*v2pb.PluginText) map[string]ManifestText {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]ManifestText, len(in))
	for lang, text := range in {
		out[lang] = ManifestText{Name: text.GetName(), Description: text.GetDescription()}
	}
	return out
}
