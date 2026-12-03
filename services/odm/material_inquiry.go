package odm

import (
	"context"
	"fmt"
	"mime/multipart"
	"regexp"
	"sort"
	"strconv"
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

func newInquiryCode() string { return "RFQ-" + strings.ToUpper(uuid.NewString()) }

// setMaterialInquiryStatusFromInquiry makes the material's inquiry status
// follow its inquiry: a processing inquiry sets 询价中, a completed one
// 已完成. Callers hold the material row lock.
func setMaterialInquiryStatusFromInquiry(ctx context.Context, materialID int64, status string) error {
	_, err := db.GetEngine(ctx).ID(materialID).Cols("inquiry_status").Update(&odm_model.Material{InquiryStatus: status})
	return err
}

// ensureNoOtherProcessingInquiry enforces one processing inquiry per
// material. exceptID is the inquiry being reopened (0 for a new one).
// Callers hold the material row lock.
func ensureNoOtherProcessingInquiry(ctx context.Context, materialID, exceptID int64) error {
	other := new(odm_model.MaterialInquiry)
	has, err := db.GetEngine(ctx).Where("material_id = ? AND status = ? AND id <> ?", materialID, odm_model.MaterialInquiryProcessing, exceptID).Asc("id").Get(other)
	if err != nil {
		return err
	}
	if has {
		return fmt.Errorf("物料 %s 已有进行中的询价单（%s），请在该询价单中继续录入报价", inquiryMaterialLabel(ctx, materialID), other.InquiryCode)
	}
	return nil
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
			// One processing inquiry per material, checked under the lock.
			err := ensureNoOtherProcessingInquiry(tx, input.MaterialID, 0)
			if err != nil {
				return err
			}
			inquiry := &odm_model.MaterialInquiry{InquiryCode: newInquiryCode(), MaterialID: input.MaterialID, Subject: input.Subject, Description: strings.TrimSpace(input.Description), ExpectedQuoteDate: input.ExpectedQuoteDate, Remark: strings.TrimSpace(input.Remark), Status: "processing", CreatedBy: doer.ID}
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
			if err = setMaterialInquiryStatusFromInquiry(tx, input.MaterialID, odm_model.MaterialInquiryProcessing); err != nil {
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

type MaterialQuoteInput struct{ Price, Currency, PriceUnit, QuoteDate, ValidUntil, Remark string }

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
		choices, err := loadDictionaryChoices(tx, []string{currencyDictionary, quantityUnitDictionary})
		if err != nil {
			return err
		}
		input.Currency, err = activeDictionaryCode(choices[currencyDictionary], input.Currency, "", "报价币种", 10)
		if err != nil {
			return err
		}
		input.PriceUnit, err = activeDictionaryCode(choices[quantityUnitDictionary], strings.TrimSpace(input.PriceUnit), "", "报价计价单位", 30)
		if err != nil {
			return err
		}
		prior := new(odm_model.MaterialInquirySupplier)
		ok, err := db.GetEngine(tx).Where("inquiry_id = ? AND supplier_id = ?", inquiryID, supplierID).Desc("revision").Get(prior)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("供应商不属于本询价单")
		}
		quote := &odm_model.MaterialInquirySupplier{InquiryID: inquiryID, SupplierID: supplierID, SupplierName: prior.SupplierName, Revision: prior.Revision + 1, Price: input.Price, Currency: input.Currency, PriceUnit: input.PriceUnit, QuoteDate: input.QuoteDate, ValidUntil: input.ValidUntil, Remark: input.Remark, CreatedBy: doer.ID}
		if _, err = db.GetEngine(tx).Insert(quote); err != nil {
			return err
		}
		// A new revision of the supplier whose quote was chosen supersedes
		// it: the effective unit price has to be chosen again.
		if inquiry.Effective != nil && inquiry.Effective.SupplierID == supplierID {
			if _, err = db.GetEngine(tx).ID(inquiryID).Cols("effective_quote_id").Update(&odm_model.MaterialInquiry{}); err != nil {
				return err
			}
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
	item.Latest, item.Effective = compareInquiryQuotes(item.Quotes, item.EffectiveQuoteID)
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
		// Reload under the lock.
		if item, err = GetMaterialInquiry(tx, doer, id); err != nil {
			return err
		}
		if status == odm_model.MaterialInquiryCompleted && item.Effective == nil {
			return fmt.Errorf("请先选定有效单价，再完成询价单")
		}
		if status == odm_model.MaterialInquiryCompleted && strings.TrimSpace(item.Effective.PriceUnit) == "" {
			return fmt.Errorf("有效报价未登记计价单位，请录入报价修订并重新选定")
		}
		if status == odm_model.MaterialInquiryProcessing && item.Status != odm_model.MaterialInquiryProcessing {
			if err = ensureNoOtherProcessingInquiry(tx, item.MaterialID, item.ID); err != nil {
				return err
			}
		}
		if _, err = db.GetEngine(tx).ID(id).Cols("status").Update(&odm_model.MaterialInquiry{Status: status}); err != nil {
			return err
		}
		// The material's inquiry status follows its inquiry.
		return setMaterialInquiryStatusFromInquiry(tx, item.MaterialID, status)
	})
}

// compareInquiryQuotes returns the newest quoted revision of each supplier,
// cheapest first, and the effective quote when it is still such a revision.
func compareInquiryQuotes(quotes []*odm_model.MaterialInquirySupplier, effectiveID int64) ([]*odm_model.MaterialInquirySupplier, *odm_model.MaterialInquirySupplier) {
	newest := map[int64]*odm_model.MaterialInquirySupplier{}
	for _, q := range quotes {
		if q.Revision <= 0 {
			continue
		}
		if prior := newest[q.SupplierID]; prior == nil || q.Revision > prior.Revision {
			newest[q.SupplierID] = q
		}
	}
	latest := make([]*odm_model.MaterialInquirySupplier, 0, len(newest))
	var effective *odm_model.MaterialInquirySupplier
	for _, q := range newest {
		latest = append(latest, q)
		if effectiveID > 0 && q.ID == effectiveID {
			effective = q
		}
	}
	sort.Slice(latest, func(i, j int) bool {
		a, _ := strconv.ParseFloat(latest[i].Price, 64)
		b, _ := strconv.ParseFloat(latest[j].Price, 64)
		if latest[i].Currency != latest[j].Currency {
			return latest[i].Currency < latest[j].Currency
		}
		if latest[i].PriceUnit != latest[j].PriceUnit {
			return latest[i].PriceUnit < latest[j].PriceUnit
		}
		if a != b {
			return a < b
		}
		return latest[i].SupplierID < latest[j].SupplierID
	})
	return latest, effective
}

// effectiveQuoteCurrency is the only currency an effective unit price may
// have: product cost is calculated in CNY (PRD §24.3) and conversion rules
// are not confirmed yet.
const effectiveQuoteCurrency = "CNY"

// SetInquiryEffectiveQuote chooses a supplier's newest quote revision as the
// effective unit price of a processing inquiry.
func SetInquiryEffectiveQuote(ctx context.Context, doer *user_model.User, inquiryID, quoteID int64) error {
	return db.WithTx(ctx, func(tx context.Context) error {
		item, err := GetMaterialInquiry(tx, doer, inquiryID)
		if err != nil {
			return err
		}
		if err = lockInquiryMaterial(tx, item.MaterialID); err != nil {
			return err
		}
		if item, err = GetMaterialInquiry(tx, doer, inquiryID); err != nil {
			return err
		}
		if item.Status != odm_model.MaterialInquiryProcessing {
			return fmt.Errorf("已完成询价不能更改有效单价，请先重新开启")
		}
		var chosen *odm_model.MaterialInquirySupplier
		for _, q := range item.Latest {
			if q.ID == quoteID {
				chosen = q
			}
		}
		if chosen == nil {
			return fmt.Errorf("只能选择各供应商最新的一次报价作为有效单价")
		}
		if strings.TrimSpace(chosen.PriceUnit) == "" {
			return fmt.Errorf("这次报价未登记计价单位，请录入一条带计价单位的报价修订")
		}
		if chosen.Currency != effectiveQuoteCurrency {
			return fmt.Errorf("有效单价须为 %s 报价", effectiveQuoteCurrency)
		}
		if price, err := strconv.ParseFloat(chosen.Price, 64); err != nil || price <= 0 {
			return fmt.Errorf("报价金额须大于 0 才能作为有效单价")
		}
		if chosen.ValidUntil != "" && chosen.ValidUntil < time.Now().Format("2006-01-02") {
			return fmt.Errorf("该报价已过有效期，不能作为有效单价")
		}
		_, err = db.GetEngine(tx).ID(inquiryID).Cols("effective_quote_id").Update(&odm_model.MaterialInquiry{EffectiveQuoteID: chosen.ID})
		return err
	})
}

// AddInquirySupplier adds an enabled supplier to a processing inquiry
// (revision 0, awaiting a quote). Inquiries created for inquiry tasks start
// without suppliers.
func AddInquirySupplier(ctx context.Context, doer *user_model.User, inquiryID, supplierID int64) error {
	return db.WithTx(ctx, func(tx context.Context) error {
		item, err := GetMaterialInquiry(tx, doer, inquiryID)
		if err != nil {
			return err
		}
		if err = lockInquiryMaterial(tx, item.MaterialID); err != nil {
			return err
		}
		if item, err = GetMaterialInquiry(tx, doer, inquiryID); err != nil {
			return err
		}
		if item.Status != odm_model.MaterialInquiryProcessing {
			return fmt.Errorf("已完成询价不能添加供应商，请先重新开启")
		}
		for _, q := range item.Quotes {
			if q.SupplierID == supplierID {
				return fmt.Errorf("该供应商已在本询价单中")
			}
		}
		supplier, err := odm_model.GetSupplierByID(tx, supplierID)
		if err != nil || supplier.Status != "enabled" {
			return fmt.Errorf("供应商不存在或已停用")
		}
		quote := &odm_model.MaterialInquirySupplier{InquiryID: inquiryID, SupplierID: supplierID, SupplierName: supplier.SupplierName, Price: "0", Revision: 0, CreatedBy: doer.ID}
		_, err = db.GetEngine(tx).Insert(quote)
		return err
	})
}
func ListMaterialFiles(ctx context.Context, materialID, inquiryID, quoteID int64) ([]*odm_model.MaterialAttachment, error) {
	items := make([]*odm_model.MaterialAttachment, 0)
	err := db.GetEngine(ctx).Where("material_id = ? AND inquiry_id = ? AND quote_id = ?", materialID, inquiryID, quoteID).Asc("id").Find(&items)
	return items, err
}
