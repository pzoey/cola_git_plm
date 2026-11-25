// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	"gitea.dev/models/unittest"
	user_model "gitea.dev/models/user"
	"github.com/stretchr/testify/require"
)

func customerTestUser(t *testing.T, name string, active, prohibited bool, kind user_model.UserType) *user_model.User {
	t.Helper()
	user := &user_model.User{Name: name, LowerName: name, FullName: "人员 " + name, Email: name + "@example.test", IsActive: active, ProhibitLogin: prohibited, Type: kind}
	_, err := db.GetEngine(t.Context()).Insert(user)
	require.NoError(t, err)
	return user
}

func customerTestRecord(t *testing.T, code string, ownerID int64) *odm_model.Customer {
	t.Helper()
	require.NoError(t, CreateCustomer(t.Context(), CustomerInput{CustomerCode: code, CustomerName: "测试客户", OwnerID: ownerID}))
	item := new(odm_model.Customer)
	has, err := db.GetEngine(t.Context()).Where("customer_code = ?", code).Get(item)
	require.NoError(t, err)
	require.True(t, has)
	return item
}

func customerTestAdmin(t *testing.T) *user_model.User {
	t.Helper()
	admin := customerTestUser(t, "cust005-admin", true, false, user_model.UserTypeIndividual)
	admin.IsAdmin = true
	_, err := db.GetEngine(t.Context()).ID(admin.ID).Cols("is_admin").Update(admin)
	require.NoError(t, err)
	return admin
}

func TestCustomerTeamMembershipRoundTrip(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	admin := customerTestAdmin(t)
	first := customerTestUser(t, "cust005-member1", true, false, user_model.UserTypeIndividual)
	second := customerTestUser(t, "cust005-member2", true, false, user_model.UserTypeIndividual)
	customer := customerTestRecord(t, "CUST005-TEAM", first.ID)
	other := customerTestRecord(t, "CUST005-OTHER", 0)
	for _, id := range []int64{first.ID, second.ID} {
		require.NoError(t, AddCustomerTeamMember(ctx, admin, customer.ID, id))
	}
	require.NoError(t, AddCustomerTeamMember(ctx, admin, other.ID, first.ID))
	require.ErrorContains(t, AddCustomerTeamMember(ctx, admin, customer.ID, first.ID), "重复添加")
	_, err := db.GetEngine(ctx).Insert(&odm_model.CustomerTeamMember{CustomerID: customer.ID, UserID: first.ID})
	require.Error(t, err, "database independently rejects duplicate membership")
	saved, err := GetCustomer(ctx, customer.ID)
	require.NoError(t, err)
	display, err := GetCustomerTeamDisplay(ctx, saved)
	require.NoError(t, err)
	require.Len(t, display.Members, 2)
	require.Equal(t, first.FullName, display.Members[0].FullName)
	require.NoError(t, RemoveCustomerTeamMember(ctx, admin, customer.ID, first.ID))
	require.ErrorContains(t, RemoveCustomerTeamMember(ctx, admin, customer.ID, first.ID), "不在当前客户团队")
	saved, err = GetCustomer(ctx, customer.ID)
	require.NoError(t, err)
	require.Equal(t, first.ID, saved.OwnerID, "removing a member cannot clear the owner")
	members, err := odm_model.ListCustomerTeamMembers(ctx, customer.ID)
	require.NoError(t, err)
	require.Len(t, members, 1)
	otherMembers, err := odm_model.ListCustomerTeamMembers(ctx, other.ID)
	require.NoError(t, err)
	require.Len(t, otherMembers, 1)
	require.NoError(t, AddCustomerTeamMember(ctx, admin, customer.ID, first.ID), "a removed member can be added again")
}

func TestCustomerTeamRejectsInvalidPeopleAndCustomers(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	admin := customerTestAdmin(t)
	customer := customerTestRecord(t, "CUST005-INVALID", 0)
	inactive := customerTestUser(t, "cust005-inactive", false, false, user_model.UserTypeIndividual)
	blocked := customerTestUser(t, "cust005-blocked", true, true, user_model.UserTypeIndividual)
	org := customerTestUser(t, "cust005-org", true, false, user_model.UserTypeOrganization)
	bot := customerTestUser(t, "cust005-bot", true, false, user_model.UserTypeBot)
	for _, id := range []int64{0, -1, 99999999, inactive.ID, blocked.ID, org.ID, bot.ID} {
		require.Error(t, AddCustomerTeamMember(ctx, admin, customer.ID, id))
		if id != 0 {
			require.Error(t, SetCustomerOwner(ctx, admin, customer.ID, id))
		}
	}
	require.Error(t, AddCustomerTeamMember(ctx, admin, 99999999, admin.ID))
	require.Error(t, RemoveCustomerTeamMember(ctx, admin, 99999999, admin.ID))
	require.Error(t, RemoveCustomerTeamMember(ctx, admin, customer.ID, 0))
	require.Error(t, SetCustomerOwner(ctx, admin, 99999999, admin.ID))
	members, err := odm_model.ListCustomerTeamMembers(ctx, customer.ID)
	require.NoError(t, err)
	require.Empty(t, members)
}

func TestCustomerTeamManagementPermission(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	admin := customerTestAdmin(t)
	owner := customerTestUser(t, "cust005-owner", true, false, user_model.UserTypeIndividual)
	customer := customerTestRecord(t, "CUST005-PERM", owner.ID)
	require.NoError(t, AddCustomerTeamMember(ctx, admin, customer.ID, owner.ID))
	for _, actor := range []*user_model.User{nil, owner, {ID: 99999999, IsAdmin: true, IsActive: true}} {
		require.ErrorIs(t, AddCustomerTeamMember(ctx, actor, customer.ID, admin.ID), ErrCustomerTeamPermission)
		require.ErrorIs(t, RemoveCustomerTeamMember(ctx, actor, customer.ID, owner.ID), ErrCustomerTeamPermission)
		require.ErrorIs(t, SetCustomerOwner(ctx, actor, customer.ID, admin.ID), ErrCustomerTeamPermission)
	}
	// Recheck persisted privileges even when the caller holds an older admin object.
	_, err := db.GetEngine(ctx).ID(admin.ID).Cols("is_admin").Update(&user_model.User{IsAdmin: false})
	require.NoError(t, err)
	require.ErrorIs(t, AddCustomerTeamMember(ctx, admin, customer.ID, admin.ID), ErrCustomerTeamPermission)
	require.ErrorIs(t, RemoveCustomerTeamMember(ctx, admin, customer.ID, owner.ID), ErrCustomerTeamPermission)
	require.ErrorIs(t, SetCustomerOwner(ctx, admin, customer.ID, 0), ErrCustomerTeamPermission)
	saved, err := GetCustomer(ctx, customer.ID)
	require.NoError(t, err)
	require.Equal(t, owner.ID, saved.OwnerID)
	members, err := odm_model.ListCustomerTeamMembers(ctx, customer.ID)
	require.NoError(t, err)
	require.Len(t, members, 1)
}

func TestCustomerAssignmentPreservesBusinessAssociations(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	admin := customerTestAdmin(t)
	person := customerTestUser(t, "cust005-person", true, false, user_model.UserTypeIndividual)
	customer := customerTestRecord(t, "CUST005-ASSOC", 0)
	project := &odm_model.Project{ProjectCode: "CUST005-PRJ", ProjectName: "关联项目", CustomerID: customer.ID, CustomerName: customer.CustomerName, OwnerID: admin.ID, CreatedBy: admin.ID, ProjectStatus: odm_model.ProjectStatusNotStarted}
	_, err := db.GetEngine(ctx).Insert(project)
	require.NoError(t, err)
	requirement := &odm_model.ProjectRequirement{RequirementCode: "CUST005-ASSOC-REQ", CustomerID: customer.ID, Title: "独立需求", OwnerID: admin.ID, CreatedBy: admin.ID, Status: odm_model.RequirementStatusOpen}
	_, err = db.GetEngine(ctx).Insert(requirement)
	require.NoError(t, err)
	require.NoError(t, SetCustomerOwner(ctx, admin, customer.ID, person.ID))
	require.NoError(t, SetCustomerOwner(ctx, admin, customer.ID, person.ID), "unchanged assignment is valid")
	require.NoError(t, AddCustomerTeamMember(ctx, admin, customer.ID, person.ID))
	canRead, err := CanReadProject(ctx, person, project.ID)
	require.NoError(t, err)
	require.False(t, canRead, "customer membership must not grant project access")
	require.Error(t, EnsureCanReadRequirement(ctx, person, requirement))
	require.NoError(t, RemoveCustomerTeamMember(ctx, admin, customer.ID, person.ID))
	projects, err := ListCustomerProjects(ctx, customer)
	require.NoError(t, err)
	require.Len(t, projects, 1)
	require.Equal(t, admin.ID, projects[0].OwnerID)
	savedRequirement, err := odm_model.GetProjectRequirementByID(ctx, requirement.ID)
	require.NoError(t, err)
	require.Equal(t, customer.ID, savedRequirement.CustomerID)
	require.Equal(t, admin.ID, savedRequirement.OwnerID)
	require.ErrorContains(t, RemoveCustomer(ctx, customer.ID), "已经关联机会点")
	require.NoError(t, SetCustomerOwner(ctx, admin, customer.ID, 0))
	saved, err := GetCustomer(ctx, customer.ID)
	require.NoError(t, err)
	require.Zero(t, saved.OwnerID)
	require.Equal(t, customer.CustomerCode, saved.CustomerCode)
}

func TestCustomerTeamReadOnlyChecks(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	admin := customerTestAdmin(t)
	customer := customerTestRecord(t, "CUST005-CHECKS", admin.ID)
	require.NoError(t, AddCustomerTeamMember(ctx, admin, customer.ID, admin.ID))
	content, err := os.ReadFile(filepath.Join("..", "..", "docs", "cola_plm_doc", "演示闭环跟进与测试包", "sql", "08_customer_team_checks.sql"))
	require.NoError(t, err)
	// The fixture table tracker requires the statement to start with SELECT.
	lines := make([]string, 0)
	for _, line := range strings.Split(string(content), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "--") {
			lines = append(lines, line)
		}
	}
	statement := strings.Join(lines, "\n")
	rows, err := db.GetEngine(ctx).Query(statement)
	require.NoError(t, err)
	require.Len(t, rows, 5)
	for _, row := range rows {
		require.Equal(t, "PASS_DB", string(row["result"]), string(row["check_id"]))
	}
	_, err = db.GetEngine(ctx).Insert(&odm_model.CustomerTeamMember{CustomerID: 99999999, UserID: 99999999})
	require.NoError(t, err)
	_, err = db.GetEngine(ctx).ID(customer.ID).Cols("owner_id").Update(&odm_model.Customer{OwnerID: -1})
	require.NoError(t, err)
	rows, err = db.GetEngine(ctx).Query(statement)
	require.NoError(t, err)
	results := make(map[string]string, len(rows))
	for _, row := range rows {
		results[string(row["check_id"])] = string(row["result"])
	}
	require.Equal(t, "FAIL", results["DB-CUSTOMER-TEAM-CUSTOMER"])
	require.Equal(t, "FAIL", results["DB-CUSTOMER-OWNER-ID"])
	require.Equal(t, "REVIEW_HISTORY", results["DB-CUSTOMER-MEMBER-HISTORY"])
}

func TestCustomerOwnerRoundTrip(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	first := customerTestUser(t, "cust005-first", true, false, user_model.UserTypeIndividual)
	second := customerTestUser(t, "cust005-second", true, false, user_model.UserTypeIndividual)
	customer := customerTestRecord(t, "CUST005-OWNER", first.ID)
	require.Equal(t, first.ID, customer.OwnerID)
	require.NoError(t, UpdateCustomer(ctx, customer.ID, CustomerInput{CustomerName: "调整后", OwnerID: second.ID}))
	customer, err := GetCustomer(ctx, customer.ID)
	require.NoError(t, err)
	require.Equal(t, "CUST005-OWNER", customer.CustomerCode)
	require.Equal(t, second.ID, customer.OwnerID)
	display, err := GetCustomerTeamDisplay(ctx, customer)
	require.NoError(t, err)
	require.Equal(t, second.FullName, display.Owner.FullName)
	require.Empty(t, display.Members, "assignment must not implicitly add a member")
	require.NoError(t, UpdateCustomer(ctx, customer.ID, CustomerInput{CustomerName: "未分配"}))
	customer, err = GetCustomer(ctx, customer.ID)
	require.NoError(t, err)
	require.Zero(t, customer.OwnerID, "clearing the owner persists zero")
}

func TestCustomerRejectInvalidOwners(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	valid := customerTestUser(t, "cust005-valid", true, false, user_model.UserTypeIndividual)
	inactive := customerTestUser(t, "cust005-inactive", false, false, user_model.UserTypeIndividual)
	prohibited := customerTestUser(t, "cust005-blocked", true, true, user_model.UserTypeIndividual)
	org := customerTestUser(t, "cust005-org", true, false, user_model.UserTypeOrganization)
	bot := customerTestUser(t, "cust005-bot", true, false, user_model.UserTypeBot)
	customer := customerTestRecord(t, "CUST005-VALID", valid.ID)
	for index, id := range []int64{-1, 99999999, inactive.ID, prohibited.ID, org.ID, bot.ID} {
		require.Error(t, CreateCustomer(ctx, CustomerInput{CustomerCode: fmt.Sprintf("CUST005-BAD-%d", index), CustomerName: "无效分配", OwnerID: id}))
		require.Error(t, UpdateCustomer(ctx, customer.ID, CustomerInput{CustomerName: "不得保存", OwnerID: id}))
		saved, err := GetCustomer(ctx, customer.ID)
		require.NoError(t, err)
		require.Equal(t, valid.ID, saved.OwnerID)
		require.Equal(t, customer.CustomerName, saved.CustomerName)
	}
}

func TestCustomerHistoricalPeopleDisplay(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	inactive := customerTestUser(t, "cust005-old", false, false, user_model.UserTypeIndividual)
	customer := customerTestRecord(t, "CUST005-HISTORY", 0)
	customer.OwnerID = 99999999
	require.NoError(t, odm_model.UpdateCustomer(ctx, customer))
	_, err := db.GetEngine(ctx).Insert(&odm_model.CustomerTeamMember{CustomerID: customer.ID, UserID: inactive.ID}, &odm_model.CustomerTeamMember{CustomerID: customer.ID, UserID: 99999998})
	require.NoError(t, err)
	display, err := GetCustomerTeamDisplay(ctx, customer)
	require.NoError(t, err)
	require.True(t, display.Owner.Missing)
	require.Len(t, display.Members, 2)
	require.False(t, display.Members[0].Available)
	require.False(t, display.Members[0].Missing)
	require.True(t, display.Members[1].Missing)
}

func TestCustomerDeleteProtectsRequirementsAndCleansMembers(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	customer := customerTestRecord(t, "CUST005-DELETE", 0)
	_, err := db.GetEngine(ctx).Insert(&odm_model.CustomerTeamMember{CustomerID: customer.ID, UserID: 1})
	require.NoError(t, err)
	requirement := &odm_model.ProjectRequirement{RequirementCode: "CUST005-REQ", CustomerID: customer.ID, Title: "保留引用", OwnerID: 1, CreatedBy: 1, Status: odm_model.RequirementStatusOpen}
	_, err = db.GetEngine(ctx).Insert(requirement)
	require.NoError(t, err)
	require.ErrorContains(t, RemoveCustomer(ctx, customer.ID), "已经关联需求")
	members, err := odm_model.ListCustomerTeamMembers(ctx, customer.ID)
	require.NoError(t, err)
	require.Len(t, members, 1)
	_, err = db.GetEngine(ctx).ID(requirement.ID).Delete(new(odm_model.ProjectRequirement))
	require.NoError(t, err)
	require.NoError(t, RemoveCustomer(ctx, customer.ID))
	members, err = odm_model.ListCustomerTeamMembers(ctx, customer.ID)
	require.NoError(t, err)
	require.Empty(t, members)
	_, err = GetCustomer(ctx, customer.ID)
	require.Error(t, err)
}
