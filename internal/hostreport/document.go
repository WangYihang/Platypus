package hostreport

import "time"

type section struct {
	ID, Title string
	Blocks    []block
}

// document is a report in one language.
type document struct {
	Language Language
	// Kind is what it is, Title whose, Footer says both and when.
	Kind, Title, Footer string
	Made                time.Time
	Head                []block
	ContentsTitle       string
	Contents            block
	Sections            []section
	// Appendix has the long lists, in small type.
	AppendixTitle string
	Appendix      []section
}
