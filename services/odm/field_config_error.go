// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"errors"

	"gitea.dev/modules/log"
)

// FieldConfigErrorMessage is the only text a business user sees when the
// category field configuration of a record can not be read or does not fit.
// Business pages never mention how the fields are configured.
const FieldConfigErrorMessage = "部分字段暂时无法显示，请联系管理员"

// fieldConfigError keeps the configuration detail in the server log and
// returns the generic message for the page.
func fieldConfigError(detail error) error {
	if detail != nil {
		log.Warn("ODM 字段配置无法使用：%v", detail)
	}
	return errors.New(FieldConfigErrorMessage)
}
