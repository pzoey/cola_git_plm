// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"gitea.dev/models/db"
	mail_model "gitea.dev/models/mail"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/validation"
)

var ErrCustomerContactPermission = errors.New("无权维护该客户的联系人")

// CustomerContactInput is one external contact of a customer. Email is
// required and unique across all customers, ignoring case.
type CustomerContactInput struct {
	Name, Email, Phone, Title, Remark string
	IsPrimary                         bool
}

func (in *CustomerContactInput) normalize() error {
	in.Name = strings.TrimSpace(in.Name)
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	in.Phone = strings.TrimSpace(in.Phone)
	in.Title = strings.TrimSpace(in.Title)
	in.Remark = strings.TrimSpace(in.Remark)
	switch {
	case in.Name == "":
		return fmt.Errorf("请填写联系人姓名")
	case utf8.RuneCountInString(in.Name) > 100:
		return fmt.Errorf("联系人姓名不能超过 100 个字")
	case in.Email == "":
		return fmt.Errorf("请填写联系人邮箱")
	case utf8.RuneCountInString(in.Email) > 255 || !validation.IsEmailAddressValid(in.Email):
		return fmt.Errorf("联系人邮箱格式不正确")
	case utf8.RuneCountInString(in.Phone) > 50:
		return fmt.Errorf("联系电话不能超过 50 个字")
	case utf8.RuneCountInString(in.Title) > 100:
		return fmt.Errorf("职务不能超过 100 个字")
	case utf8.RuneCountInString(in.Remark) > 500:
		return fmt.Errorf("备注不能超过 500 个字")
	}
	return nil
}

// ensureCanMaintainCustomerContact requires an active person who may read the
// customer under the data permission. The route has already checked
// odm:customer:contact-manage; an unapproved customer cannot be changed.
func ensureCanMaintainCustomerContact(ctx context.Context, actor *user_model.User, customerID int64) error {
	if actor == nil || actor.ID <= 0 {
		return ErrCustomerContactPermission
	}
	current, err := user_model.GetUserByID(ctx, actor.ID)
	if err != nil {
		if user_model.IsErrUserNotExist(err) {
			return ErrCustomerContactPermission
		}
		return err
	}
	if !current.IsIndividual() || !current.IsActive || current.ProhibitLogin {
		return ErrCustomerContactPermission
	}
	if err := EnsureBusinessReadable(ctx, current, "customer", customerID); err != nil {
		return ErrCustomerContactPermission
	}
	return EnsureBusinessWritable(ctx, "customer", customerID)
}

// ListCustomerContacts lists contacts of a customer the caller already read.
func ListCustomerContacts(ctx context.Context, customerID int64) ([]*odm_model.CustomerContact, error) {
	return odm_model.ListCustomerContacts(ctx, customerID)
}

// PrimaryCustomerContact returns the primary contact, or nil when none exists.
func PrimaryCustomerContact(ctx context.Context, customerID int64) (*odm_model.CustomerContact, error) {
	return odm_model.GetPrimaryCustomerContact(ctx, customerID)
}

func customerContactEmailTaken() error {
	return fmt.Errorf("该邮箱已被其他客户联系人使用")
}

func clearPrimaryContacts(ctx context.Context, customerID, exceptID int64) error {
	_, err := db.GetEngine(ctx).Where("customer_id = ? AND is_primary = ? AND id <> ?", customerID, true, exceptID).
		Cols("is_primary").Update(&odm_model.CustomerContact{IsPrimary: false})
	return err
}

func CreateCustomerContact(ctx context.Context, actor *user_model.User, customerID int64, input CustomerContactInput) (*odm_model.CustomerContact, error) {
	if err := input.normalize(); err != nil {
		return nil, err
	}
	if err := ensureCanMaintainCustomerContact(ctx, actor, customerID); err != nil {
		return nil, err
	}
	var created *odm_model.CustomerContact
	insertAttempted := false
	err := db.WithTx(ctx, func(ctx context.Context) error {
		if _, err := odm_model.GetCustomerByIDForUpdate(ctx, customerID); err != nil {
			return err
		}
		taken, err := odm_model.CustomerContactEmailExists(ctx, input.Email, 0)
		if err != nil {
			return err
		}
		if taken {
			return customerContactEmailTaken()
		}
		existing, err := odm_model.ListCustomerContacts(ctx, customerID)
		if err != nil {
			return err
		}
		sortOrder := 0
		for _, item := range existing {
			sortOrder = max(sortOrder, item.SortOrder)
		}
		contact := &odm_model.CustomerContact{
			CustomerID: customerID, Name: input.Name, Email: input.Email, Phone: input.Phone,
			Title: input.Title, Remark: input.Remark, SortOrder: sortOrder + 1,
			// The first contact of a customer is always the primary one.
			IsPrimary: len(existing) == 0 || input.IsPrimary,
		}
		if contact.IsPrimary {
			if err := clearPrimaryContacts(ctx, customerID, 0); err != nil {
				return err
			}
		}
		insertAttempted = true
		if _, err := db.GetEngine(ctx).Insert(contact); err != nil {
			return err
		}
		created = contact
		return nil
	})
	if err != nil && insertAttempted {
		if taken, checkErr := odm_model.CustomerContactEmailExists(ctx, input.Email, 0); checkErr == nil && taken {
			return nil, customerContactEmailTaken()
		}
	}
	if err != nil {
		return nil, err
	}
	return created, nil
}

func UpdateCustomerContact(ctx context.Context, actor *user_model.User, customerID, contactID int64, input CustomerContactInput) error {
	if err := input.normalize(); err != nil {
		return err
	}
	if err := ensureCanMaintainCustomerContact(ctx, actor, customerID); err != nil {
		return err
	}
	updateAttempted := false
	err := db.WithTx(ctx, func(ctx context.Context) error {
		if _, err := odm_model.GetCustomerByIDForUpdate(ctx, customerID); err != nil {
			return err
		}
		contact, err := odm_model.GetCustomerContact(ctx, customerID, contactID)
		if err != nil {
			return err
		}
		taken, err := odm_model.CustomerContactEmailExists(ctx, input.Email, contactID)
		if err != nil {
			return err
		}
		if taken {
			return customerContactEmailTaken()
		}
		contact.Name, contact.Email, contact.Phone = input.Name, input.Email, input.Phone
		contact.Title, contact.Remark = input.Title, input.Remark
		// A customer keeps exactly one primary contact; the current one can only
		// be replaced by marking another contact, never switched off here.
		if input.IsPrimary && !contact.IsPrimary {
			if err := clearPrimaryContacts(ctx, customerID, contactID); err != nil {
				return err
			}
			contact.IsPrimary = true
		}
		updateAttempted = true
		_, err = db.GetEngine(ctx).ID(contactID).Cols("name", "email", "phone", "title", "remark", "is_primary").Update(contact)
		return err
	})
	if err != nil && updateAttempted {
		if taken, checkErr := odm_model.CustomerContactEmailExists(ctx, input.Email, contactID); checkErr == nil && taken {
			return customerContactEmailTaken()
		}
	}
	return err
}

// SetPrimaryCustomerContact makes one contact primary and clears the old one.
func SetPrimaryCustomerContact(ctx context.Context, actor *user_model.User, customerID, contactID int64) error {
	if err := ensureCanMaintainCustomerContact(ctx, actor, customerID); err != nil {
		return err
	}
	return db.WithTx(ctx, func(ctx context.Context) error {
		if _, err := odm_model.GetCustomerByIDForUpdate(ctx, customerID); err != nil {
			return err
		}
		contact, err := odm_model.GetCustomerContact(ctx, customerID, contactID)
		if err != nil {
			return err
		}
		if contact.IsPrimary {
			return nil
		}
		if err := clearPrimaryContacts(ctx, customerID, contactID); err != nil {
			return err
		}
		_, err = db.GetEngine(ctx).ID(contactID).Cols("is_primary").Update(&odm_model.CustomerContact{IsPrimary: true})
		return err
	})
}

// DeleteCustomerContact removes one contact. When the primary contact is
// removed, the remaining contact with the first sort order becomes primary.
func DeleteCustomerContact(ctx context.Context, actor *user_model.User, customerID, contactID int64) error {
	if err := ensureCanMaintainCustomerContact(ctx, actor, customerID); err != nil {
		return err
	}
	return db.WithTx(ctx, func(ctx context.Context) error {
		if _, err := odm_model.GetCustomerByIDForUpdate(ctx, customerID); err != nil {
			return err
		}
		contact, err := odm_model.GetCustomerContact(ctx, customerID, contactID)
		if err != nil {
			return err
		}
		used, err := mail_model.ContactHasMatchedMail(ctx, contactID)
		if err != nil {
			return err
		}
		if used {
			return fmt.Errorf("该联系人已匹配邮件，不能删除")
		}
		if _, err := db.GetEngine(ctx).ID(contactID).Delete(new(odm_model.CustomerContact)); err != nil {
			return err
		}
		if !contact.IsPrimary {
			return nil
		}
		next := new(odm_model.CustomerContact)
		has, err := db.GetEngine(ctx).Where("customer_id = ?", customerID).Asc("sort_order").Asc("id").Get(next)
		if err != nil || !has {
			return err
		}
		_, err = db.GetEngine(ctx).ID(next.ID).Cols("is_primary").Update(&odm_model.CustomerContact{IsPrimary: true})
		return err
	})
}
