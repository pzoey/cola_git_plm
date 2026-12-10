// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"errors"
	"fmt"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

var ErrCustomerTeamPermission = errors.New("无权管理客户负责人或客户团队")

// CanManageCustomerTeam follows the existing customer master-data boundary.
// Membership or responsibility alone does not grant management privileges.
func CanManageCustomerTeam(actor *user_model.User) bool {
	return actor != nil && actor.IsIndividual() && actor.IsActive && !actor.ProhibitLogin && actor.IsAdmin
}

func ensureCanManageCustomerTeam(ctx context.Context, actor *user_model.User) error {
	if actor == nil || actor.ID <= 0 {
		return ErrCustomerTeamPermission
	}
	current, err := user_model.GetUserByID(ctx, actor.ID)
	if err != nil {
		if user_model.IsErrUserNotExist(err) {
			return ErrCustomerTeamPermission
		}
		return err
	}
	if !CanManageCustomerTeam(current) {
		return ErrCustomerTeamPermission
	}
	return nil
}

// ensureCanChangeCustomerOwner allows any active person whose route already
// holds odm:customer:owner-change, as long as the customer is inside the
// person's data permission. Team members stay limited to CanManageCustomerTeam.
func ensureCanChangeCustomerOwner(ctx context.Context, actor *user_model.User, customerID int64) error {
	if actor == nil || actor.ID <= 0 {
		return ErrCustomerTeamPermission
	}
	current, err := user_model.GetUserByID(ctx, actor.ID)
	if err != nil {
		if user_model.IsErrUserNotExist(err) {
			return ErrCustomerTeamPermission
		}
		return err
	}
	if !current.IsIndividual() || !current.IsActive || current.ProhibitLogin {
		return ErrCustomerTeamPermission
	}
	if err := EnsureBusinessReadable(ctx, current, "customer", customerID); err != nil {
		return ErrCustomerTeamPermission
	}
	return nil
}

// SetCustomerOwner changes the owner of one customer. The caller's route
// checks odm:customer:owner-change; the data permission is checked here.
func SetCustomerOwner(ctx context.Context, actor *user_model.User, customerID, ownerID int64) error {
	if err := ensureCanChangeCustomerOwner(ctx, actor, customerID); err != nil {
		return err
	}
	return db.WithTx(ctx, func(ctx context.Context) error {
		customer, err := odm_model.GetCustomerByIDForUpdate(ctx, customerID)
		if err != nil {
			return err
		}
		if err := requireUnfinished(ctx, "odm_customer", customer.ID, unfinishedOwnershipConds.Customer, finishedCustomerOwnerMessage); err != nil {
			return err
		}
		if err := validateCustomerOwner(ctx, ownerID); err != nil {
			return err
		}
		if customer.OwnerID == ownerID {
			return nil
		}
		_, err = db.GetEngine(ctx).ID(customerID).Cols("owner_id").Update(&odm_model.Customer{OwnerID: ownerID})
		return err
	})
}

func AddCustomerTeamMember(ctx context.Context, actor *user_model.User, customerID, userID int64) error {
	if err := ensureCanManageCustomerTeam(ctx, actor); err != nil {
		return err
	}
	insertAttempted := false
	err := db.WithTx(ctx, func(ctx context.Context) error {
		if _, err := odm_model.GetCustomerByIDForUpdate(ctx, customerID); err != nil {
			return err
		}
		if err := validateCustomerPerson(ctx, userID); err != nil {
			return err
		}
		exists, err := odm_model.HasCustomerTeamMember(ctx, customerID, userID)
		if err != nil {
			return err
		}
		if exists {
			return fmt.Errorf("该人员已在客户团队中，请勿重复添加")
		}
		insertAttempted = true
		_, err = db.GetEngine(ctx).Insert(&odm_model.CustomerTeamMember{CustomerID: customerID, UserID: userID})
		return err
	})
	// The unique key also guards concurrent requests. Check after rollback so a
	// PostgreSQL transaction aborted by a duplicate insert is not queried again.
	if err != nil && insertAttempted {
		if exists, checkErr := odm_model.HasCustomerTeamMember(ctx, customerID, userID); checkErr == nil && exists {
			return fmt.Errorf("该人员已在客户团队中，请勿重复添加")
		}
	}
	return err
}

func RemoveCustomerTeamMember(ctx context.Context, actor *user_model.User, customerID, userID int64) error {
	if err := ensureCanManageCustomerTeam(ctx, actor); err != nil {
		return err
	}
	if userID <= 0 {
		return fmt.Errorf("客户团队成员不正确")
	}
	return db.WithTx(ctx, func(ctx context.Context) error {
		if _, err := odm_model.GetCustomerByIDForUpdate(ctx, customerID); err != nil {
			return err
		}
		// A historical inactive/deleted account must still be removable. This
		// deletes only this customer's membership, never an owner or other team.
		affected, err := db.GetEngine(ctx).Where("customer_id = ? AND user_id = ?", customerID, userID).Delete(new(odm_model.CustomerTeamMember))
		if err != nil {
			return err
		}
		if affected == 0 {
			return fmt.Errorf("该人员不在当前客户团队中")
		}
		return nil
	})
}

// CustomerPersonDisplay intentionally exposes only name and account, not private
// email or Gitea profile fields. Missing historical users do not break the page.
type CustomerPersonDisplay struct {
	UserID    int64
	Name      string
	FullName  string
	Available bool
	Missing   bool
}

type CustomerTeamDisplay struct {
	Owner   *CustomerPersonDisplay
	Members []*CustomerPersonDisplay
}

func customerPersonDisplay(id int64, user *user_model.User) *CustomerPersonDisplay {
	person := &CustomerPersonDisplay{UserID: id, Missing: user == nil}
	if user != nil {
		person.Name, person.FullName = user.Name, user.FullName
		person.Available = user.IsIndividual() && user.IsActive && !user.ProhibitLogin
	}
	return person
}

func GetCustomerTeamDisplay(ctx context.Context, customer *odm_model.Customer) (*CustomerTeamDisplay, error) {
	members, err := odm_model.ListCustomerTeamMembers(ctx, customer.ID)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(members)+1)
	if customer.OwnerID > 0 {
		ids = append(ids, customer.OwnerID)
	}
	for _, member := range members {
		ids = append(ids, member.UserID)
	}
	users, err := user_model.GetUsersByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]*user_model.User, len(users))
	for _, user := range users {
		byID[user.ID] = user
	}
	display := &CustomerTeamDisplay{Members: make([]*CustomerPersonDisplay, 0, len(members))}
	if customer.OwnerID > 0 {
		display.Owner = customerPersonDisplay(customer.OwnerID, byID[customer.OwnerID])
	}
	for _, member := range members {
		display.Members = append(display.Members, customerPersonDisplay(member.UserID, byID[member.UserID]))
	}
	return display, nil
}

func validateCustomerPerson(ctx context.Context, userID int64) error {
	if userID <= 0 {
		return fmt.Errorf("请选择有效的系统用户")
	}
	user, err := user_model.GetUserByID(ctx, userID)
	if err != nil {
		if user_model.IsErrUserNotExist(err) {
			return fmt.Errorf("所选系统用户不存在")
		}
		return err
	}
	if !user.IsIndividual() || !user.IsActive || user.ProhibitLogin {
		return fmt.Errorf("所选系统用户不可用，请选择有效的系统用户")
	}
	return nil
}

func validateCustomerOwner(ctx context.Context, ownerID int64) error {
	if ownerID == 0 {
		return nil
	}
	return validateCustomerPerson(ctx, ownerID)
}
