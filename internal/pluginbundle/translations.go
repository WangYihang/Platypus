package pluginbundle

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxTranslations          = 20
	maxTranslatedName        = 60
	maxTranslatedDescription = 4000
)

// languageRegexp matches a language code such as zh or pt-BR. Which languages
// are shown is up to the web UI and the website: an agent does not have to
// know a language to accept a plugin.
var languageRegexp = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z0-9]{2,8})?$`)

func (m *Manifest) validateTranslations() []error {
	var errs []error
	if len(m.Translations) > maxTranslations {
		errs = append(errs, fmt.Errorf("translations: %d languages, at most %d are allowed", len(m.Translations), maxTranslations))
	}
	for lang, text := range m.Translations {
		if !languageRegexp.MatchString(lang) {
			errs = append(errs, fmt.Errorf("translations: %q is not a language code such as zh", lang))
			continue
		}
		where := "translations." + lang
		if text == (ManifestText{}) {
			errs = append(errs, fmt.Errorf("%s has neither name nor description", where))
		}
		errs = append(errs, checkTranslated(where+".name", text.Name, maxTranslatedName, "")...)
		errs = append(errs, checkTranslated(where+".description", text.Description, maxTranslatedDescription, "\n\t")...)
	}
	return errs
}

// checkTranslated refuses what shows as something else than it is: text of
// blanks, control characters but those in allowed, and the invisible ones that
// turn the direction of writing. "" is a text that is not there.
func checkTranslated(where, text string, limit int, allowed string) []error {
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
