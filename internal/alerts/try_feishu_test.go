package alerts

import (
	"flag"
	"testing"

	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/translate"
)

var (
	tryFeishu    = flag.String("feishu", "", "webhook URL of a Feishu bot to send the example cards to")
	tryFeishuKey = flag.String("feishu-key", "", "signing secret of that bot, if it has one")
)

// To see the cards in a real group:
//
//	PLATYPUS_SKIP_POSTGRES=1 go test ./internal/alerts -run TryFeishu -v -feishu https://open.feishu.cn/open-apis/bot/v2/hook/…
func TestTryFeishu(t *testing.T) {
	if *tryFeishu == "" {
		t.Skip("no -feishu")
	}
	w := NewChannels(nil, notify.NewWebhookClient(notify.Allowed{}), "", nil)
	settings := storage.ChannelSettings{settingURL: *tryFeishu, settingSigningKey: *tryFeishuKey}
	now, offline, online := exampleFacts()
	for name, facts := range map[string][]*hostFacts{"offline": {offline}, "online": {online}, "both": {offline, online}} {
		m := aboutMessage(translate.Chinese, now, everySwitch, facts...)
		m.now = w.now() // of the signature
		if err := sendFeishu(t.Context(), w, settings, m); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
