package hostreport

import (
	_ "embed" // the texts
	"encoding/json"
	"fmt"
	"strings"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/translate"
)

// Language is one that reports can be read in.
type Language translate.Language

// The languages of the web UI.
const (
	English = Language(translate.English)
	Chinese = Language(translate.Chinese)
)

// Chinese texts of reports, by the English.
//
//go:embed texts/zh-CN.json
var ownJSON []byte

var own = func() (out map[string]string) {
	if err := json.Unmarshal(ownJSON, &out); err != nil {
		panic(fmt.Sprintf("hostreport: %v", err))
	}
	return out
}()

// t is an English text in the language, as Sprintf writes it. A text that
// the language does not have stays English.
func (l Language) t(english string, args ...any) string {
	format := english
	if s, ok := own[english]; ok && l == Chinese {
		format = s
	}
	if len(args) == 0 {
		return format
	}
	return fmt.Sprintf(format, args...)
}

// word is the web UI's word for an identifier, or else the identifier with
// spaces.
func (l Language) word(group, id string) string {
	return translate.Language(l).Word(group, id, strings.ReplaceAll(id, "_", " "))
}

func (l Language) sectionTitle(sec *operations.ReportSection) string {
	return translate.Language(l).Word("section", sec.Section, sec.Title)
}
