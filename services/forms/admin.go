// Copyright 2014 The Gogs Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package forms

import (
	"gitea.dev/modules/structs"
	"gitea.dev/modules/web/middleware"
)

// AdminCreateUserForm form for admin to create user
type AdminCreateUserForm struct {
	middleware.FormDefaultValidator
	LoginType          string `binding:"Required"`
	LoginName          string
	UserName           string                 `binding:"Required;Username;MaxSize(40)"`
	UserType           structs.UserTypeString `binding:"In(,User,Bot)"`
	Email              string                 `binding:"Required;Email;MaxSize(254)"`
	Password           string                 `binding:"MaxSize(255)"`
	SendNotify         bool
	MustChangePassword bool
	Visibility         structs.VisibleType
}

// AdminCreateBadgeForm form for admin to create badge
type AdminCreateBadgeForm struct {
	middleware.FormDefaultValidator
	Slug        string `binding:"Required;BadgeSlug" locale:"admin.badges.slug"`
	Description string `binding:"Required" locale:"admin.badges.description"`
	ImageURL    string `binding:"ValidUrl" locale:"admin.badges.image_url"`
}

// AdminEditBadgeForm form for admin to edit badge
type AdminEditBadgeForm struct {
	middleware.FormDefaultValidator
	Description string `binding:"Required" locale:"admin.badges.description"`
	ImageURL    string `binding:"ValidUrl" locale:"admin.badges.image_url"`
}

// AdminEditUserForm is the ODM account edit form. Gitea code-hosting fields
// (login source, visibility, repository limits, git hooks, ...) are not part of it,
// so the edit handler never writes them.
type AdminEditUserForm struct {
	middleware.FormDefaultValidator
	UserName      string `binding:"Username;MaxSize(40)"`
	FullName      string `binding:"MaxSize(100)"`
	Email         string `binding:"Required;Email;MaxSize(254)"`
	Password      string `binding:"MaxSize(255)"`
	Language      string `binding:"MaxSize(5)"`
	Active        bool
	Admin         bool
	ProhibitLogin bool
	Reset2FA      bool `form:"reset_2fa"`

	// Business fields, only applied to individual accounts.
	IsManagement     bool
	DepartmentID     int64
	SupervisorName   string `binding:"MaxSize(40)"`
	EmploymentStatus string `binding:"In(,active,resigned)"`
	JobNumber        string `binding:"MaxSize(128)"`
	Title            string `binding:"MaxSize(255)"`
	Mobile           string `binding:"MaxSize(100)"`
}

// AdminDashboardForm form for admin dashboard operations
type AdminDashboardForm struct {
	middleware.FormDefaultValidator
	Op   string `binding:"Required"`
	From string
}
