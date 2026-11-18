// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package setting

// Portal secrets are server-only configuration. Never expose this struct in templates.
var ODMPortal = struct {
	Enabled        bool
	WebsiteURL     string
	KeyID          string
	Secret         string
	PreviousKeyID  string
	PreviousSecret string
	SenderEmail    string
	DefaultOwnerID int64
	MaxFileSize    int64
	MaxTotalSize   int64
	MaxFiles       int
	AllowedTypes   string
}{}

func loadODMPortalFrom(rootCfg ConfigProvider) {
	sec := rootCfg.Section("odm.portal")
	ODMPortal.Enabled = sec.Key("ENABLED").MustBool(false)
	ODMPortal.WebsiteURL = sec.Key("WEBSITE_URL").MustString("")
	ODMPortal.KeyID = sec.Key("KEY_ID").MustString("")
	ODMPortal.Secret = sec.Key("SECRET").MustString("")
	ODMPortal.PreviousKeyID = sec.Key("PREVIOUS_KEY_ID").MustString("")
	ODMPortal.PreviousSecret = sec.Key("PREVIOUS_SECRET").MustString("")
	ODMPortal.SenderEmail = sec.Key("SENDER_EMAIL").MustString("")
	ODMPortal.DefaultOwnerID = sec.Key("DEFAULT_OWNER_ID").MustInt64(0)
	ODMPortal.MaxFileSize = max(int64(1), min(sec.Key("MAX_FILE_SIZE_MB").MustInt64(20), int64(100))) << 20
	ODMPortal.MaxTotalSize = max(ODMPortal.MaxFileSize, min(sec.Key("MAX_TOTAL_SIZE_MB").MustInt64(50), int64(500))<<20)
	ODMPortal.MaxFiles = max(1, min(sec.Key("MAX_FILES").MustInt(5), 20))
	ODMPortal.AllowedTypes = sec.Key("ALLOWED_TYPES").MustString(".pdf,.docx,.xlsx,.pptx,.txt,.md,.csv,.json,.png,.jpg,.jpeg,.gif,.webp,.zip")
}
