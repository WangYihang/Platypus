-- The language of a channel's messages (#644): 'en-US' or 'zh-CN'.

ALTER TABLE alert_channels ADD COLUMN language TEXT NOT NULL DEFAULT 'en-US';
