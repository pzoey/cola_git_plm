package odm

import (
	"fmt"
	"mime/multipart"
	"net/http"
	"strconv"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/httplib"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/storage"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

func materialUploads(ctx *context.Context) ([]*multipart.FileHeader, []*multipart.FileHeader, []int64, bool) {
	files, remove, ok := readRequirementUploads(ctx)
	if !ok {
		return nil, nil, nil, false
	}
	var images []*multipart.FileHeader
	if ctx.Req.MultipartForm != nil {
		images = ctx.Req.MultipartForm.File["images"]
	}
	return images, files, remove, true
}
func materialURL(id int64) string { return fmt.Sprintf("%s/odm/materials/%d", setting.AppSubURL, id) }
func workspaceURL(productID, versionID int64) string {
	return fmt.Sprintf("%s/odm/products/%d/workspace?version_id=%d", setting.AppSubURL, productID, versionID)
}

func FrontMaterialForm(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	productID := ctx.PathParamInt64("productID")
	versionID := ctx.FormInt64("version_id")
	var material *odm_model.Material
	if id > 0 {
		var err error
		material, err = odm_service.EnsureMaterialAccess(ctx, ctx.Doer, id)
		if err != nil {
			ctx.NotFound()
			return
		}
	}
	categoryID := ctx.FormInt64("category_id")
	if categoryID == 0 && material != nil {
		categoryID = material.CategoryID
	}
	if err := loadMaterialEditData(ctx, material, categoryID); err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Material"] = material
	ctx.Data["SelectedCategoryID"] = categoryID
	ctx.Data["Title"] = "物料录入"
	action := setting.AppSubURL + "/odm/materials/new"
	if id > 0 {
		action = materialURL(id) + "/edit"
		files, err := odm_service.ListMaterialFiles(ctx, id, 0, 0)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		ctx.Data["MaterialFiles"] = files
	}
	if productID > 0 {
		w, err := odm_service.GetOrCreateCommitWorkspace(ctx, ctx.Doer, productID, versionID)
		if err != nil {
			ctx.HTTPError(http.StatusConflict, err.Error())
			return
		}
		ctx.Data["Workspace"] = w
		ctx.Data["ProductID"] = productID
		ctx.Data["CurrentVersionID"] = versionID
		action = fmt.Sprintf("%s/odm/products/%d/materials/new", setting.AppSubURL, productID)
	}
	ctx.Data["FormAction"] = action
	ctx.HTML(http.StatusOK, "odm/material_form")
}
func FrontMaterialSave(ctx *context.Context) {
	images, files, remove, ok := materialUploads(ctx)
	if !ok {
		return
	}
	input, err := readMaterialInput(ctx)
	input.Model = ctx.FormTrim("model")
	input.Manufacturer = ctx.FormTrim("manufacturer")
	id := ctx.PathParamInt64("id")
	productID := ctx.PathParamInt64("productID")
	versionID := ctx.FormInt64("version_id")
	if err != nil {
		ctx.HTTPError(http.StatusBadRequest, err.Error())
		return
	}
	var existing *odm_model.Material
	if id > 0 {
		existing, err = odm_service.EnsureMaterialAccess(ctx, ctx.Doer, id)
		if err != nil {
			ctx.NotFound()
			return
		}
	}
	// The form never changes the status: enabling or disabling has its own
	// button (odm:material:status). A new material starts enabled.
	input.Status = "enabled"
	if existing != nil {
		input.Status = existing.Status
	}
	// Purchase price, shelf life, minimum order quantity and storage condition
	// are only read from the form with odm:material:purchase-price; without it
	// the stored values are kept and a new material leaves them empty.
	if !hasPerm(ctx, "odm:material:purchase-price") {
		input.PurchasePrice, input.Currency, input.MinPurchaseQty, input.ShelfLifeDays, input.StorageCondition = 0, "", 0, 0, ""
		if existing != nil {
			input.PurchasePrice = existing.PurchasePrice
			input.Currency = existing.Currency
			input.MinPurchaseQty = existing.MinPurchaseQty
			input.ShelfLifeDays = existing.ShelfLifeDays
			input.StorageCondition = existing.StorageCondition
		}
	}
	if productID > 0 {
		expected, err := readWorkspaceExpectation(ctx)
		if err == nil {
			err = odm_service.StageWorkspaceMaterial(ctx, ctx.Doer, productID, versionID, expected, input, images, files)
		}
		if err != nil {
			ctx.HTTPError(http.StatusConflict, err.Error())
			return
		}
		ctx.Flash.Success("物料建档已加入待提交清单，提交成功后生成物料档案")
		ctx.Redirect(workspaceURL(productID, versionID))
		return
	}
	material, err := odm_service.SaveMaterialRecord(ctx, ctx.Doer, id, input, images, files, remove)
	if err != nil {
		ctx.HTTPError(http.StatusBadRequest, err.Error())
		return
	}
	ctx.Flash.Success("物料已保存")
	ctx.Redirect(materialURL(material.ID))
}
func MaterialFileDownload(ctx *context.Context) {
	a, err := odm_service.GetReadableMaterialFile(ctx, ctx.Doer, ctx.PathParamInt64("attachmentID"))
	if err != nil {
		ctx.NotFound()
		return
	}
	file, err := storage.Attachments.Open(a.RelativePath())
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	defer file.Close()
	disposition := httplib.ContentDispositionAttachment
	if a.Kind == "image" && ctx.FormBool("preview") {
		disposition = httplib.ContentDispositionInline
	}
	httplib.ServeUserContentByFile(ctx.Req, ctx.Resp, file, httplib.ServeHeaderOptions{Filename: a.Name, ContentDisposition: disposition, ContentType: a.MIME})
}
func MaterialInquiryStatus(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if err := odm_service.SetMaterialInquiryStatus(ctx, ctx.Doer, id, ctx.FormTrim("inquiry_status")); err != nil {
		ctx.HTTPError(http.StatusBadRequest, err.Error())
		return
	}
	ctx.Redirect(materialURL(id))
}

func parseMaterialIDs(values []string) ([]int64, error) {
	ids := make([]int64, 0, len(values))
	for _, value := range values {
		id, err := strconv.ParseInt(value, 10, 64)
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("物料或供应商编号无效")
		}
		ids = append(ids, id)
	}
	return ids, nil
}
func MaterialInquiryCreate(ctx *context.Context) {
	_, files, _, ok := materialUploads(ctx)
	if !ok {
		return
	}
	productID := ctx.PathParamInt64("productID")
	versionID := ctx.FormInt64("version_id")
	// 出错时回到发起询价页并提示；表单输入不保留。
	formURL := materialURL(ctx.PathParamInt64("id")) + "/inquiries/new"
	if productID > 0 {
		formURL = fmt.Sprintf("%s/odm/products/%d/inquiries/new?version_id=%d", setting.AppSubURL, productID, versionID)
	}
	ids, err := parseMaterialIDs(ctx.Req.PostForm["material_ids"])
	if err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(formURL)
		return
	}
	if productID == 0 && (len(ids) != 1 || ids[0] != ctx.PathParamInt64("id")) {
		ctx.Flash.Error("询价物料与入口不一致")
		ctx.Redirect(formURL)
		return
	}
	inputs := make([]odm_service.MaterialInquiryInput, 0, len(ids))
	for _, id := range ids {
		suppliers, err := parseMaterialIDs(ctx.Req.PostForm[fmt.Sprintf("supplier_ids_%d", id)])
		if err != nil {
			ctx.Flash.Error(err.Error())
			ctx.Redirect(formURL)
			return
		}
		inputs = append(inputs, odm_service.MaterialInquiryInput{MaterialID: id, Subject: ctx.FormTrim("subject"), Description: ctx.FormString("description"), ExpectedQuoteDate: ctx.FormTrim("expected_quote_date"), Remark: ctx.FormString("remark"), SupplierIDs: suppliers})
	}
	var inquiries []*odm_model.MaterialInquiry
	if productID > 0 {
		inquiries, err = odm_service.CreateProductMaterialInquiries(ctx, ctx.Doer, productID, versionID, inputs, files)
	} else {
		inquiries, err = odm_service.CreateMaterialInquiries(ctx, ctx.Doer, inputs, files)
	}
	if err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(formURL)
		return
	}
	if len(inquiries) == 1 {
		if productID > 0 {
			ctx.Redirect(inquiryDetailURL(inquiries[0].ID, inquiryReturnQuery{From: inquiryReturnProduct, ProductID: productID, VersionID: versionID, Tab: "bom"}))
			return
		}
		ctx.Redirect(fmt.Sprintf("%s/odm/inquiries/%d", setting.AppSubURL, inquiries[0].ID))
		return
	}
	ctx.Flash.Success(fmt.Sprintf("已创建 %d 张独立询价单，可从各物料询价历史继续跟进", len(inquiries)))
	ctx.Redirect(fmt.Sprintf("%s/odm/products/%d?version_id=%d&tab=bom", setting.AppSubURL, productID, versionID))
}
func MaterialInquiryDetail(ctx *context.Context) {
	inquiry, err := odm_service.GetMaterialInquiry(ctx, ctx.Doer, ctx.PathParamInt64("inquiryID"))
	if err != nil {
		ctx.NotFound()
		return
	}
	material, err := odm_service.EnsureMaterialAccess(ctx, ctx.Doer, inquiry.MaterialID)
	if err != nil {
		ctx.NotFound()
		return
	}
	suppliers, _, err := odm_service.ListSuppliersForUser(ctx, ctx.Doer, odm_model.SupplierListOptions{Status: "enabled", Page: 1, PageSize: 10000})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	measurement, err := odm_service.MaterialMeasurementOptions(ctx, "", "")
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["MaterialMeasurements"] = measurement
	ctx.Data["QuantityUnitLabels"] = measurement.UnitLabels
	ctx.Data["Suppliers"] = suppliers
	ctx.Data["Title"] = inquiry.Subject
	ctx.Data["Inquiry"] = inquiry
	ctx.Data["Inquiries"] = []*odm_model.MaterialInquiry{inquiry}
	ctx.Data["Material"] = material
	if err := attachMaterialCategoryOwner(ctx, material.CategoryID); err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if err := resolveInquiryReturn(ctx, inquiry); err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	// 完成询价条件：参与供应商（第 0 次为参与记录）、已报价供应商和有效单价。
	// 有效单价以比价结果为准；被新报价取代的选定不算已选定。
	supplierCount := 0
	for _, q := range inquiry.Quotes {
		if q.Revision == 0 {
			supplierCount++
		}
	}
	ctx.Data["InquirySupplierCount"] = supplierCount
	ctx.Data["InquiryQuotedCount"] = len(inquiry.Latest)
	ctx.Data["InquiryHasEffective"] = inquiry.Effective != nil
	ctx.Data["InquiryHistoryHideNew"] = true
	ctx.HTML(http.StatusOK, "odm/material_inquiry_detail")
}
func MaterialQuoteCreate(ctx *context.Context) {
	_, files, _, ok := materialUploads(ctx)
	if !ok {
		return
	}
	id := ctx.PathParamInt64("inquiryID")
	err := odm_service.RecordMaterialQuote(ctx, ctx.Doer, id, ctx.PathParamInt64("supplierID"), odm_service.MaterialQuoteInput{Price: ctx.FormTrim("price"), Currency: ctx.FormTrim("currency"), PriceUnit: ctx.FormTrim("price_unit"), QuoteDate: ctx.FormTrim("quote_date"), ValidUntil: ctx.FormTrim("valid_until"), Remark: ctx.FormString("remark")}, files)
	if err != nil {
		ctx.Flash.Error(err.Error())
	}
	ctx.Redirect(inquiryDetailURL(id, parseInquiryReturn(ctx)))
}

// MaterialInquirySupplierAdd adds a supplier to a processing inquiry.
func MaterialInquirySupplierAdd(ctx *context.Context) {
	id := ctx.PathParamInt64("inquiryID")
	if err := odm_service.AddInquirySupplier(ctx, ctx.Doer, id, ctx.FormInt64("supplier_id")); err != nil {
		ctx.Flash.Error(err.Error())
	}
	ctx.Redirect(inquiryDetailURL(id, parseInquiryReturn(ctx)))
}

// MaterialInquiryEffective chooses the effective unit price of an inquiry.
func MaterialInquiryEffective(ctx *context.Context) {
	id := ctx.PathParamInt64("inquiryID")
	if err := odm_service.SetInquiryEffectiveQuote(ctx, ctx.Doer, id, ctx.FormInt64("quote_id")); err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("已选定有效单价")
	}
	ctx.Redirect(inquiryDetailURL(id, parseInquiryReturn(ctx)))
}

func MaterialInquiryUpdate(ctx *context.Context) {
	id := ctx.PathParamInt64("inquiryID")
	status := ctx.FormTrim("status")
	if status != "processing" && status != "completed" {
		ctx.HTTPError(http.StatusBadRequest, "询价状态无效")
		return
	}
	if err := odm_service.ChangeInquiryStatus(ctx, ctx.Doer, id, status); err != nil {
		ctx.Flash.Error(err.Error())
	}
	ctx.Redirect(inquiryDetailURL(id, parseInquiryReturn(ctx)))
}
func WorkspaceMaterialCancel(ctx *context.Context) {
	expected, err := readWorkspaceExpectation(ctx)
	productID := ctx.PathParamInt64("id")
	versionID := ctx.FormInt64("version_id")
	if err == nil {
		err = odm_service.CancelWorkspaceMaterial(ctx, ctx.Doer, productID, versionID, expected, ctx.FormTrim("draft_uuid"))
	}
	if err != nil {
		ctx.HTTPError(http.StatusConflict, err.Error())
		return
	}
	ctx.Redirect(workspaceURL(productID, versionID))
}
func WorkspaceTaskLink(ctx *context.Context) {
	expected, err := readWorkspaceExpectation(ctx)
	productID := ctx.PathParamInt64("id")
	versionID := ctx.FormInt64("version_id")
	if err == nil {
		err = odm_service.LinkWorkspaceTask(ctx, ctx.Doer, productID, versionID, expected, ctx.FormInt64("task_id"))
	}
	if err != nil {
		ctx.HTTPError(http.StatusConflict, err.Error())
		return
	}
	ctx.Redirect(workspaceURL(productID, versionID))
}

type inquiryMaterialOption struct {
	Material *odm_model.Material
	Ongoing  bool
}

func MaterialInquiryNew(ctx *context.Context) {
	productID := ctx.PathParamInt64("productID")
	versionID := ctx.FormInt64("version_id")
	materialID := ctx.PathParamInt64("id")
	materials := make([]*odm_model.Material, 0)
	if productID > 0 {
		if err := odm_service.EnsureUserCanWriteProductVersion(ctx, ctx.Doer, productID, versionID); err != nil {
			ctx.NotFound()
			return
		}
		lines, err := odm_model.ListBOM(ctx, versionID)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		seen := make(map[int64]bool)
		for _, line := range lines {
			if seen[line.MaterialID] {
				continue
			}
			seen[line.MaterialID] = true
			material, err := odm_service.EnsureMaterialAccess(ctx, ctx.Doer, line.MaterialID)
			if err != nil {
				continue
			}
			materials = append(materials, material)
		}
		ctx.Data["FormAction"] = fmt.Sprintf("%s/odm/products/%d/inquiries/new", setting.AppSubURL, productID)
		ctx.Data["ReturnURL"] = fmt.Sprintf("%s/odm/products/%d?tab=bom&version_id=%d", setting.AppSubURL, productID, versionID)
	} else {
		material, err := odm_service.EnsureMaterialAccess(ctx, ctx.Doer, materialID)
		if err != nil {
			ctx.NotFound()
			return
		}
		materials = append(materials, material)
		ctx.Data["FormAction"] = materialURL(materialID) + "/inquiries/new"
		ctx.Data["ReturnURL"] = materialURL(materialID)
		ctx.Data["Subject"] = material.MaterialName + " 询价"
	}
	// T21: the material choices show the shared cover thumbnail.
	if err := odm_service.ResolveMaterialCovers(ctx, materials); err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if err := odm_service.AttachMaterialStockSummaries(ctx, ctx.Doer, materials); err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	options := make([]inquiryMaterialOption, 0, len(materials))
	for _, material := range materials {
		ongoing, err := db.GetEngine(ctx).Where("material_id = ? AND status = ?", material.ID, "processing").Exist(new(odm_model.MaterialInquiry))
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		options = append(options, inquiryMaterialOption{Material: material, Ongoing: ongoing})
	}
	suppliers, _, err := odm_service.ListSuppliersForUser(ctx, ctx.Doer, odm_model.SupplierListOptions{Status: "enabled", Page: 1, PageSize: 10000})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Title"] = "发起物料询价"
	ctx.Data["ProductID"] = productID
	ctx.Data["CurrentVersionID"] = versionID
	ctx.Data["InquiryMaterials"] = options
	ctx.Data["Suppliers"] = suppliers
	ctx.HTML(http.StatusOK, "odm/material_inquiry_form")
}
