package config

// OldBot has the settings of the Feishu bot that v2.3.0 removed. They do
// nothing; without them a server that still has one would not start.
type OldBot struct {
	OldWebhook       string `name:"feishu-webhook" env:"PLATYPUS_FEISHU_WEBHOOK" secret:"true" hidden:""`
	OldWebhookFile   string `name:"feishu-webhook-file" env:"PLATYPUS_FEISHU_WEBHOOK_FILE" hidden:""`
	OldSecret        string `name:"feishu-webhook-secret" env:"PLATYPUS_FEISHU_WEBHOOK_SECRET" secret:"true" hidden:""`
	OldSecretFile    string `name:"feishu-webhook-secret-file" env:"PLATYPUS_FEISHU_WEBHOOK_SECRET_FILE" hidden:""`
	OldLanguage      string `name:"notify-language" env:"PLATYPUS_NOTIFY_LANGUAGE" hidden:""`
	OldTitleTemplate string `name:"notify-title-template" env:"PLATYPUS_NOTIFY_TITLE_TEMPLATE" hidden:""`
	OldBodyTemplate  string `name:"notify-body-template" env:"PLATYPUS_NOTIFY_BODY_TEMPLATE" hidden:""`
}

// OldBotSettings names those that are set, without their values. There are
// none without an address: then the bot was off.
func (o OldBot) OldBotSettings() []string {
	if o.OldWebhook == "" && o.OldWebhookFile == "" {
		return nil
	}
	var set []string
	for _, s := range []struct{ name, value string }{
		{"--feishu-webhook", o.OldWebhook},
		{"--feishu-webhook-file", o.OldWebhookFile},
		{"--feishu-webhook-secret", o.OldSecret},
		{"--feishu-webhook-secret-file", o.OldSecretFile},
		{"--notify-language", o.OldLanguage},
		{"--notify-title-template", o.OldTitleTemplate},
		{"--notify-body-template", o.OldBodyTemplate},
	} {
		if s.value != "" {
			set = append(set, s.name)
		}
	}
	return set
}
