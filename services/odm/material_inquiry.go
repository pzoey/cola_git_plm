package odm

import (
	"context"
	"fmt"
	"mime/multipart"
	"regexp"
	"sort"
	"strings"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"github.com/google/uuid"
)

type MaterialInquiryInput struct {
	MaterialID                                      int64
	Subject, Description, ExpectedQuoteDate, Remark string
	SupplierIDs                                     []int64
	AcknowledgeOngoing                              bool
}

func validInquiryDate(value string) bool {
	if value == "" {
		return true
	}
	_, err := time.Parse("2006-01-02", value)
	return err == nil
}
func lockInquiryMaterial(ctx context.Context, id int64) error {
	_, err := db.GetEngine(ctx).Exec("UPDATE odm_material SET material_name = material_name WHERE id = ?", id)
	return err
}

// Every selected material creates its own inquiry and supplier participation.
// The entire batch is atomic; a validation/storage/database failure creates none.
func CreateMaterialInquiries(ctx context.Context, doer *user_model.User, inputs []MaterialInquiryInput, files []*multipart.FileHeader) ([]*odm_model.MaterialInquiry, error) {
	return createMaterialInquiries(ctx, doer, 0, 0, inputs, files)
}
func CreateProductMaterialInquiries(ctx context.Context, doer *user_model.User, productID, versionID int64, inputs []MaterialInquiryInput, files []*multipart.FileHeader) ([]*odm_model.MaterialInquiry, error) {
	if err := EnsureUserCanWriteProductVersion(ctx, doer, productID, versionID); err != nil {
		return nil, err
	}
	return createMaterialInquiries(ctx, doer, productID, versionID, inputs, files)
}
func createMaterialInquiries(ctx context.Context, doer *user_model.User, productID, versionID int64, inputs []MaterialInquiryInput, files []*multipart.FileHeader) ([]*odm_model.MaterialInquiry, error) {
	if doer == nil || doer.ID <= 0 {
		return nil, fmt.Errorf("请先登录")
	}
	if len(inputs) == 0 || len(inputs) > 100 {
		return nil, fmt.Errorf("每次请选择 1 至 100 个物料")
	}
	if err := guardNoApprovalFlow(ctx, "material_inquiry"); err != nil {
		return nil, err
	}
	// Acquire material locks in a stable order to avoid batch deadlocks.
	ordered := append([]MaterialInquiryInput(nil), inputs...)
	sortInquiryInputs(ordered)
	result := make([]*odm_model.MaterialInquiry, 0, len(inputs))
	var added []*odm_model.MaterialAttachment
	err := db.WithTx(ctx, func(tx context.Context) error {
		seen := make(map[int64]bool)
		for _, input := range ordered {
			if input.MaterialID <= 0 || seen[input.MaterialID] {
				return fmt.Errorf("物料参数无效或重复")
			}
			seen[input.MaterialID] = true
			if err := lockInquiryMaterial(tx, input.MaterialID); err != nil {
				return err
			}
			if _, err := EnsureMaterialAccess(tx, doer, input.MaterialID); err != nil {
				return err
			}
			if versionID > 0 {
				ok, err := db.GetEngine(tx).Where("product_version_id = ? AND material_id = ?", versionID, input.MaterialID).Exist(new(odm_model.BOM))
				if err != nil {
					return err
				}
				if !ok {
					return fmt.Errorf("所选物料不在当前产品正式 BOM 中")
				}
			}
			input.Subject = strings.TrimSpace(input.Subject)
			if input.Subject == "" || len([]rune(input.Subject)) > 255 || !validInquiryDate(input.ExpectedQuoteDate) {
				return fmt.Errorf("询价主题或期望报价日期无效")
			}
			if len(input.SupplierIDs) == 0 || len(input.SupplierIDs) > 100 {
				return fmt.Errorf("请选择供应商，最多 100 个")
			}
			ongoing, err := db.GetEngine(tx).Where("material_id = ? AND status = ?", input.MaterialID, "processing").Exist(new(odm_model.MaterialInquiry))
			if err != nil {
				return err
			}
			if ongoing && !input.AcknowledgeOngoing {
				return fmt.Errorf("物料 #%d 已有进行中的询价，请明确确认后再次发起", input.MaterialID)
			}
			// T09: a material with an open inquiry task gets no new inquiry.
			openTasks, err := odm_model.FindActiveMaterialInquiryTasks(tx, []int64{input.MaterialID})
			if err != nil {
				return err
			}
			if task := openTasks[input.MaterialID]; task != nil {
				return fmt.Errorf("物料 %s 已有进行中的询价任务（%s）", inquiryMaterialLabel(tx, input.MaterialID), task.TaskCode)
			}
			inquiry := &odm_model.MaterialInquiry{InquiryCode: "RFQ-" + strings.ToUpper(uuid.NewString()), MaterialID: input.MaterialID, Subject: input.Subject, Description: strings.TrimSpace(input.Description), ExpectedQuoteDate: input.ExpectedQuoteDate, Remark: strings.TrimSpace(input.Remark), Status: "processing", CreatedBy: doer.ID}
			if _, err = db.GetEngine(tx).Insert(inquiry); err != nil {
				return err
			}
			suppliers := make(map[int64]bool)
			for _, id := range input.SupplierIDs {
				if suppliers[id] {
					return fmt.Errorf("供应商重复")
				}
				suppliers[id] = true
				supplier, err := odm_model.GetSupplierByID(tx, id)
				if err != nil || supplier.Status != "enabled" {
					return fmt.Errorf("供应商不存在或已停用")
				}
				quote := &odm_model.MaterialInquirySupplier{InquiryID: inquiry.ID, SupplierID: id, SupplierName: supplier.SupplierName, Price: "0", Revision: 0, CreatedBy: doer.ID}
				if _, err = db.GetEngine(tx).Insert(quote); err != nil {
					return err
				}
			}
			attachments, err := storeMaterialFiles(files, doer.ID, false)
			added = append(added, attachments...)
			if err != nil {
				return err
			}
			for _, a := range attachments {
				a.MaterialID = input.MaterialID
				a.InquiryID = inquiry.ID
				if _, err = db.GetEngine(tx).Insert(a); err != nil {
					return err
				}
			}
			if _, err = db.GetEngine(tx).ID(input.MaterialID).Cols("inquiry_status").Update(&odm_model.Material{InquiryStatus: "processing"}); err != nil {
				return err
			}
			result = append(result, inquiry)
		}
		return nil
	})
	if err != nil {
		cleanupMaterialFiles(added)
		return nil, err
	}
	return result, nil
}
func sortInquiryInputs(inputs []MaterialInquiryInput) {
	sort.Slice(inputs, func(i, j int) bool { return inputs[i].MaterialID < inputs[j].MaterialID })
}

type MaterialQuoteInput struct{ Price, Currency, QuoteDate, ValidUntil, Remark string }

var inquiryPricePattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,11})(\.[0-9]{1,6})?$`)
var inquiryCurrencyPattern = regexp.MustCompile(`^[A-Z]{3,10}$`)

func RecordMaterialQuote(ctx context.Context, doer *user_model.User, inquiryID, supplierID int64, input MaterialQuoteInput, files []*multipart.FileHeader) error {
	input.Price = strings.TrimSpace(input.Price)
	input.Currency = strings.ToUpper(strings.TrimSpace(input.Currency))
	if !inquiryPricePattern.MatchString(input.Price) || !inquiryCurrencyPattern.MatchString(input.Currency) || input.QuoteDate == "" || !validInquiryDate(input.QuoteDate) || !validInquiryDate(input.ValidUntil) || (input.ValidUntil != "" && input.ValidUntil < input.QuoteDate) {
		return fmt.Errorf("报价金额、币种、报价日期或有效期无效")
	}
	var added []*odm_model.MaterialAttachment
	err := db.WithTx(ctx, func(tx context.Context) error {
		inquiry, err := GetMaterialInquiry(tx, doer, inquiryID)
		if err != nil {
			return err
		}
		if err = lockInquiryMaterial(tx, inquiry.MaterialID); err != nil {
			return err
		}
		// Reload after waiting for the material lock, including inquiry status.
		inquiry, err = GetMaterialInquiry(tx, doer, inquiryID)
		if err != nil {
			return err
		}
		if inquiry.Status != "processing" {
			return fmt.Errorf("已完成询价不能录入报价，请先重新开启")
		}
		prior := new(odm_model.MaterialInquirySupplier)
		ok, err := db.GetEngine(tx).Where("inquiry_id = ? AND supplier_id = ?", inquiryID, supplierID).Desc("revision").Get(prior)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("供应商不属于本询价单")
		}
		quote := &odm_model.MaterialInquirySupplier{InquiryID: inquiryID, SupplierID: supplierID, SupplierName: prior.SupplierName, Revision: prior.Revision + 1, Price: input.Price, Currency: input.Currency, QuoteDate: input.QuoteDate, ValidUntil: input.ValidUntil, Remark: input.Remark, CreatedBy: doer.ID}
		if _, err = db.GetEngine(tx).Insert(quote); err != nil {
			return err
		}
		added, err = storeMaterialFiles(files, doer.ID, false)
		if err != nil {
			return err
		}
		for _, a := range added {
			a.MaterialID = inquiry.MaterialID
			a.InquiryID = inquiryID
			a.QuoteID = quote.ID
			if _, err = db.GetEngine(tx).Insert(a); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		cleanupMaterialFiles(added)
	}
	return err
}

func GetMaterialInquiry(ctx context.Context, doer *user_model.User, id int64) (*odm_model.MaterialInquiry, error) {
	item := new(odm_model.MaterialInquiry)
	ok, err := db.GetEngine(ctx).ID(id).Get(item)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("询价单不存在")
	}
	if _, err = EnsureMaterialAccess(ctx, doer, item.MaterialID); err != nil {
		return nil, err
	}
	item.Quotes = make([]*odm_model.MaterialInquirySupplier, 0)
	if err = db.GetEngine(ctx).Where("inquiry_id = ?", id).Asc("supplier_id").Desc("revision").Find(&item.Quotes); err != nil {
		return nil, err
	}
	for _, q := range item.Quotes {
		q.Attachments, err = ListMaterialFiles(ctx, item.MaterialID, id, q.ID)
		if err != nil {
			return nil, err
		}
	}
	item.Attachments, err = ListMaterialFiles(ctx, item.MaterialID, id, 0)
	return item, err
}
func ListMaterialInquiries(ctx context.Context, doer *user_model.User, id int64) ([]*odm_model.MaterialInquiry, error) {
	if _, err := EnsureMaterialAccess(ctx, doer, id); err != nil {
		return nil, err
	}
	items := make([]*odm_model.MaterialInquiry, 0)
	if err := db.GetEngine(ctx).Where("material_id = ?", id).Desc("created_at", "id").Find(&items); err != nil {
		return nil, err
	}
	for i, item := range items {
		var err error
		items[i], err = GetMaterialInquiry(ctx, doer, item.ID)
		if err != nil {
			return nil, err
		}
	}
	return items, nil
}
func SetMaterialInquiryStatus(ctx context.Context, doer *user_model.User, id int64, status string) error {
	if !odm_model.ValidMaterialInquiryStatus(status) {
		return fmt.Errorf("询价状态无效")
	}
	if _, err := EnsureMaterialAccess(ctx, doer, id); err != nil {
		return err
	}
	_, err := db.GetEngine(ctx).ID(id).Cols("inquiry_status").Update(&odm_model.Material{InquiryStatus: status})
	return err
}
func ChangeInquiryStatus(ctx context.Context, doer *user_model.User, id int64, status string) error {
	if status != "processing" && status != "completed" {
		return fmt.Errorf("询价单状态无效")
	}
	return db.WithTx(ctx, func(tx context.Context) error {
		item, err := GetMaterialInquiry(tx, doer, id)
		if err != nil {
			return err
		}
		if err = lockInquiryMaterial(tx, item.MaterialID); err != nil {
			return err
		}
		_, err = db.GetEngine(tx).ID(id).Cols("status").Update(&odm_model.MaterialInquiry{Status: status})
		return err
	})
}
func ListMaterialFiles(ctx context.Context, materialID, inquiryID, quoteID int64) ([]*odm_model.MaterialAttachment, error) {
	items := make([]*odm_model.MaterialAttachment, 0)
	err := db.GetEngine(ctx).Where("material_id = ? AND inquiry_id = ? AND quote_id = ?", materialID, inquiryID, quoteID).Asc("id").Find(&items)
	return items, err
}
