// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"testing"

	odm_model "gitea.dev/models/odm"

	"github.com/stretchr/testify/require"
)

func TestMailNavigationUnderSales(t *testing.T) {
	const mailPath = "/user/settings/mail"

	require.NoError(t, ValidateMenuResourceRegistry())
	_, personalRegistered := lookupMenuResourceDefinition("personal")
	require.False(t, personalRegistered, "the old parent had no other children")
	mail, ok := lookupMenuResourceDefinition(MenuCodeMail)
	require.True(t, ok)
	require.Equal(t, "business_sales", mail.ParentCode)
	require.Equal(t, mailPath, mail.Path)
	require.Equal(t, MenuCodeMail, MenuCodeForPath(mailPath+"/accounts"))

	for _, tc := range []struct {
		name   string
		grants []string
		mail   bool
	}{
		{"only mail", []string{MenuCodeMail}, true},
		{"sales without mail", []string{"customer"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var resources []*odm_model.MenuResource
			for _, code := range []string{"business", "business_sales", "customer", MenuCodeMail, MenuCodeProductionAssistant} {
				def, ok := lookupMenuResourceDefinition(code)
				require.True(t, ok, code)
				resources = append(resources, &odm_model.MenuResource{
					Code: def.Code, ParentCode: def.ParentCode, MenuType: def.MenuType,
					Path: def.Path, SortOrder: def.SortOrder,
				})
			}
			allowed := map[string]bool{MenuCodeProductionAssistant: true}
			for _, code := range tc.grants {
				allowed[code] = true
			}
			nav := &Navigation{
				ActiveCode: MenuCodeForPath(mailPath),
				codes:      map[string]bool{},
				resolve: func() ([]*MenuTreeNode, bool) {
					return filterMenuTree(buildMenuTree(resources), func(node *MenuTreeNode) (bool, bool) {
						grant := allowed[node.Code]
						return grant, grant
					}), false
				},
			}

			top := nav.TopGroups()
			require.Len(t, top, 1)
			require.Len(t, top[0].Children, 1, "the workshop remains hidden")
			sales := top[0].Children[0]
			require.Equal(t, "business_sales", sales.Code)
			require.Len(t, sales.Children, 1, "parent group does not grant sibling pages")
			require.Equal(t, tc.grants[0], sales.Children[0].Code)
			require.Equal(t, tc.mail, nav.Can(MenuCodeMail))
			require.Equal(t, tc.mail, sales.Active)
			require.Equal(t, tc.mail, sales.Children[0].Active)
			require.Nil(t, nav.SideGroup(), "mail keeps its own full-width workspace")
			if tc.mail {
				require.Equal(t, mailPath, sales.Children[0].Path)
				require.Equal(t, mailPath, nav.HomePath)
			}
		})
	}
}
