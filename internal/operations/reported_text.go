package operations

import (
	"strings"
	"unicode"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// CleanReported removes control characters from every text in a message
// an agent sent about its host. PostgreSQL stores no NUL, and the others
// have no place in a hostname or a vendor's name; some firmware pads its
// names with them.
func CleanReported(m proto.Message) { cleanMessage(m.ProtoReflect()) }

func cleanMessage(m protoreflect.Message) {
	m.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		switch {
		case fd.IsMap():
			// Not stored: the network interfaces of a sys-info answer.
		case fd.IsList():
			for i, l := 0, v.List(); i < l.Len(); i++ {
				if w := cleanValue(fd, l.Get(i)); fd.Kind() == protoreflect.StringKind {
					l.Set(i, w)
				}
			}
		default:
			if w := cleanValue(fd, v); fd.Kind() == protoreflect.StringKind {
				m.Set(fd, w)
			}
		}
		return true
	})
}

// cleanValue returns v without control characters if it is a text, and
// cleans it in place if it is a message.
func cleanValue(fd protoreflect.FieldDescriptor, v protoreflect.Value) protoreflect.Value {
	switch fd.Kind() {
	case protoreflect.StringKind:
		return protoreflect.ValueOfString(strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}, v.String()))
	case protoreflect.MessageKind:
		cleanMessage(v.Message())
	}
	return v
}
