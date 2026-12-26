package alerts

import "strings"

// Advice is the end of a reason that says what to do about it. What is
// stored of a channel is the whole reason.
type Advice string

const (
	AdviceSigningKey Advice = ": check the signing key"
	AdviceChat       Advice = ": check the chat id, and that the bot was added to it or was sent /start"
	AdviceDeviceKey  Advice = ": check the device key"
	AdviceKeyword    Advice = `: make "` + dingtalkKeyword + `" one of its keywords`
	AdviceSettings   Advice = "; enter them again"
)

// Advices are all of them.
var Advices = []Advice{AdviceSigningKey, AdviceChat, AdviceDeviceKey, AdviceKeyword, AdviceSettings}

// SplitAdvice parts a reason in its cause and its advice, "" without one.
func SplitAdvice(reason string) (cause string, advice Advice) {
	for _, a := range Advices {
		if cause, ok := strings.CutSuffix(reason, string(a)); ok {
			return cause, a
		}
	}
	return reason, ""
}
