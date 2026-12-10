// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"errors"
	"net/mail"
	"slices"
	"strings"
	"time"

	audit_model "gitea.dev/models/audit"
	"gitea.dev/models/db"
	mail_model "gitea.dev/models/mail"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/services/audit"
	mail_service "gitea.dev/services/mail"

	"xorm.io/builder"
)

var (
	ErrMailContactUnavailable = errors.New("没有可确认的客户联系人，请检查客户联系人邮箱")
	ErrMailContactRequired    = errors.New("请先确认邮件匹配的客户联系人")
	ErrMailLeadSelection      = errors.New("请选择当前客户下有权查看的线索")
)

const MailLeadPageSize = 15

// MailBusinessContext is limited to the mail owner and business objects the
// caller can read. Matched remains true even if the contact becomes invisible.
type MailBusinessContext struct {
	Matched   bool
	Contact   *odm_model.CustomerContact
	Customer  *odm_model.Customer
	LeadLinks []*odm_model.Lead
}

func mailContactAddresses(message *mail_model.Message) []string {
	var parsed []*mail.Address
	switch message.Direction {
	case "in":
		address, err := mail.ParseAddress(message.FromAddress)
		if err == nil {
			parsed = append(parsed, address)
		}
	case "out":
		for _, field := range []string{message.ToAddresses, message.CcAddresses} {
			if field == "" {
				continue
			}
			list, err := mail.ParseAddressList(field)
			if err != nil {
				return nil
			}
			parsed = append(parsed, list...)
		}
	}
	unique := make(map[string]bool, len(parsed))
	addresses := make([]string, 0, len(parsed))
	for _, item := range parsed {
		address := strings.ToLower(strings.TrimSpace(item.Address))
		if address != "" && !unique[address] {
			unique[address] = true
			addresses = append(addresses, address)
		}
	}
	return addresses
}

// matchMailContact never accepts a contact supplied by the client. It only
// matches exact, normalized message addresses against the contact directory.
func matchMailContact(ctx context.Context, message *mail_model.Message) (*odm_model.CustomerContact, error) {
	addresses := mailContactAddresses(message)
	if len(addresses) == 0 {
		return nil, nil
	}
	account, err := mail_service.Account(ctx, message.UserID, message.AccountID)
	if err != nil {
		return nil, err
	}
	var contacts []*odm_model.CustomerContact
	if err := db.GetEngine(ctx).In("email", addresses).Find(&contacts); err != nil {
		return nil, err
	}
	var match *odm_model.CustomerContact
	for _, contact := range contacts {
		// Require exact equality even on databases with a broader collation.
		if !slices.Contains(addresses, contact.Email) || strings.EqualFold(contact.Email, account.Address) {
			continue
		}
		if message.Direction == "out" {
			_, err := user_model.GetIndividualUserByPrimaryEmail(ctx, contact.Email)
			if err == nil {
				continue
			}
			if !user_model.IsErrUserNotExist(err) {
				return nil, err
			}
			_, err = user_model.GetUserByEmail(ctx, contact.Email)
			if err == nil {
				continue
			}
			if !user_model.IsErrUserNotExist(err) {
				return nil, err
			}
		}
		if match != nil {
			return nil, nil
		}
		match = contact
	}
	return match, nil
}

func mailMatchedContact(ctx context.Context, message *mail_model.Message) (*odm_model.CustomerContact, error) {
	if message.CustomerContactID == nil {
		return nil, nil
	}
	contact := new(odm_model.CustomerContact)
	ok, err := db.GetEngine(ctx).ID(*message.CustomerContactID).Get(contact)
	if err != nil || !ok {
		return nil, err
	}
	return contact, nil
}

func GetMailBusinessContext(ctx context.Context, doer *user_model.User, message *mail_model.Message, suggest, showLinks bool) (MailBusinessContext, error) {
	var view MailBusinessContext
	if doer == nil || message == nil || doer.ID <= 0 || message.UserID != doer.ID {
		return view, mail_service.ErrNotFound
	}
	view.Matched = message.CustomerContactID != nil
	var contact *odm_model.CustomerContact
	var err error
	if view.Matched {
		contact, err = mailMatchedContact(ctx, message)
	} else if suggest {
		contact, err = matchMailContact(ctx, message)
	}
	if err != nil || contact == nil {
		return view, err
	}
	if err := EnsureBusinessReadable(ctx, doer, "customer", contact.CustomerID); err != nil {
		return view, nil
	}
	customer, err := odm_model.GetCustomerByID(ctx, contact.CustomerID)
	if err != nil {
		return view, err
	}
	view.Contact, view.Customer = contact, customer
	if view.Matched && showLinks {
		var links []*mail_model.LeadLink
		if err := db.GetEngine(ctx).Where("message_id = ?", message.ID).Asc("id").Find(&links); err != nil {
			return view, err
		}
		for _, link := range links {
			lead, err := GetReadableLead(ctx, doer, link.LeadID)
			if err == nil && lead.CustomerID == customer.ID {
				view.LeadLinks = append(view.LeadLinks, lead)
			}
		}
	}
	return view, nil
}

func ListMailLeadCandidates(ctx context.Context, doer *user_model.User, message *mail_model.Message, view MailBusinessContext, query string, page int) ([]*odm_model.Lead, int64, error) {
	return listMailLeadCandidates(ctx, doer, message, view, query, page, MailLeadPageSize)
}

func listMailLeadCandidates(ctx context.Context, doer *user_model.User, message *mail_model.Message, view MailBusinessContext, query string, page, pageSize int) ([]*odm_model.Lead, int64, error) {
	if message == nil || doer == nil || message.UserID != doer.ID {
		return nil, 0, mail_service.ErrNotFound
	}
	if !view.Matched || view.Customer == nil {
		return nil, 0, ErrMailContactRequired
	}
	unlinked := builder.NotIn("id", builder.Select("lead_id").From("odm_mail_lead_link").Where(builder.Eq{"message_id": message.ID}))
	return ListLeadsForUser(ctx, doer, odm_model.LeadListOptions{
		CustomerID: view.Customer.ID, Keyword: query, Page: page, PageSize: pageSize,
		ListSpec: odm_model.ListSpec{Filter: unlinked},
	})
}

// ConfirmMailContact is the only write for contact matching. It does not change
// an existing match, and the address-to-contact relationship is rechecked on POST.
func ConfirmMailContact(ctx context.Context, doer *user_model.User, messageID, contactID int64) error {
	if doer == nil || doer.ID <= 0 {
		return mail_service.ErrNotFound
	}
	message, err := mail_service.Message(ctx, doer.ID, messageID)
	if err != nil {
		return err
	}
	if message.CustomerContactID != nil {
		if *message.CustomerContactID == contactID {
			return nil
		}
		return ErrMailContactUnavailable
	}
	contact, err := matchMailContact(ctx, message)
	if err != nil {
		return err
	}
	if contact == nil || contact.ID != contactID {
		return ErrMailContactUnavailable
	}
	if err := EnsureBusinessReadable(ctx, doer, "customer", contact.CustomerID); err != nil {
		return ErrMailContactUnavailable
	}
	changed := false
	err = db.WithTx(ctx, func(tx context.Context) error {
		// Contact writes/deletion hold this same customer lock.
		if _, err := odm_model.GetCustomerByIDForUpdate(tx, contact.CustomerID); err != nil {
			return err
		}
		latest, err := matchMailContact(tx, message)
		if err != nil {
			return err
		}
		if latest == nil || latest.ID != contactID || latest.CustomerID != contact.CustomerID {
			return ErrMailContactUnavailable
		}
		now := time.Now()
		n, err := db.GetEngine(tx).Where("id = ? AND user_id = ? AND customer_contact_id IS NULL", messageID, doer.ID).
			NoAutoTime().Cols("customer_contact_id", "contact_confirmed_by", "contact_confirmed_at").
			Update(&mail_model.Message{CustomerContactID: &contactID, ContactConfirmedBy: doer.ID, ContactConfirmedAt: &now})
		changed = n > 0
		return err
	})
	if err != nil {
		return err
	}
	if !changed {
		current, err := mail_service.Message(ctx, doer.ID, messageID)
		if err != nil {
			return err
		}
		if current.CustomerContactID != nil && *current.CustomerContactID == contactID {
			return nil
		}
		return ErrMailContactUnavailable
	}
	audit.RecordAs(ctx, doer, audit_model.UserMailContactMatch, audit.ScopeFromUserID(ctx, doer.ID),
		"message_id", messageID, "contact_id", contact.ID)
	return nil
}

// SetMailLeadLinks adds an idempotent batch or removes one link. The same write
// locks as lead edits serialize customer changes and prevent orphaned links.
func SetMailLeadLinks(ctx context.Context, doer *user_model.User, messageID int64, leadIDs []int64, unlink bool) error {
	if doer == nil || doer.ID <= 0 {
		return mail_service.ErrNotFound
	}
	if len(leadIDs) == 0 || len(leadIDs) > MailLeadPageSize || (unlink && len(leadIDs) != 1) {
		return ErrMailLeadSelection
	}
	ids := slices.Clone(leadIDs)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	message, err := mail_service.Message(ctx, doer.ID, messageID)
	if err != nil {
		return err
	}
	contact, err := mailMatchedContact(ctx, message)
	if err != nil {
		return err
	}
	if contact == nil {
		return ErrMailContactRequired
	}
	if err := EnsureBusinessReadable(ctx, doer, "customer", contact.CustomerID); err != nil {
		return ErrMailLeadSelection
	}
	for _, id := range ids {
		if id <= 0 {
			return ErrMailLeadSelection
		}
		lead, err := GetReadableLead(ctx, doer, id)
		if err != nil || lead.CustomerID != contact.CustomerID {
			return ErrMailLeadSelection
		}
	}
	var changed []int64
	err = db.WithTx(ctx, func(tx context.Context) error {
		if _, err := db.GetEngine(tx).Where("id = ? AND user_id = ?", messageID, doer.ID).
			SetExpr("id", "id").NoAutoTime().Update(new(mail_model.Message)); err != nil {
			return err
		}
		for _, id := range ids {
			if _, err := db.GetEngine(tx).ID(id).SetExpr("id", "id").NoAutoTime().Update(new(odm_model.Lead)); err != nil {
				return err
			}
		}
		current, err := mail_service.Message(tx, doer.ID, messageID)
		if err != nil {
			return err
		}
		if current.CustomerContactID == nil || *current.CustomerContactID != contact.ID {
			return ErrMailContactRequired
		}
		for _, id := range ids {
			lead, err := GetReadableLead(tx, doer, id)
			if err != nil || lead.CustomerID != contact.CustomerID {
				return ErrMailLeadSelection
			}
			link := &mail_model.LeadLink{MessageID: messageID, LeadID: id}
			if unlink {
				n, err := db.GetEngine(tx).Where("message_id = ? AND lead_id = ?", messageID, id).Delete(new(mail_model.LeadLink))
				if err != nil {
					return err
				}
				if n > 0 {
					changed = append(changed, id)
				}
				continue
			}
			found, err := db.GetEngine(tx).Exist(link)
			if err != nil {
				return err
			}
			if !found {
				link.CreatedBy = doer.ID
				if _, err := db.GetEngine(tx).Insert(link); err != nil {
					return err
				}
				changed = append(changed, id)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	action := audit_model.UserMailLeadLink
	if unlink {
		action = audit_model.UserMailLeadUnlink
	}
	for _, id := range changed {
		audit.RecordAs(ctx, doer, action, audit.ScopeFromUserID(ctx, doer.ID), "message_id", messageID, "lead_id", id)
	}
	return nil
}
