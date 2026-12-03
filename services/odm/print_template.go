// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/log"

	"github.com/microcosm-cc/bluemonday"
)

// PrintField documents one value a print template may use.
type PrintField struct {
	Path  string // template expression, e.g. .Order.Code
	Label string
}

// PrintObject is one business object that can be printed with a template.
// Templates only see the object's document struct of pre-formatted strings.
type PrintObject struct {
	Code   string // object_type of odm_print_template
	Name   string
	Fields []PrintField
	Sample func() any
}

var printObjects = map[string]*PrintObject{}
var printObjectOrder []string

func registerPrintObject(obj *PrintObject) {
	printObjects[obj.Code] = obj
	printObjectOrder = append(printObjectOrder, obj.Code)
}

// GetPrintObject returns a registered print object or nil.
func GetPrintObject(code string) *PrintObject { return printObjects[code] }

// ListPrintObjects lists the registered print objects in registration order.
func ListPrintObjects() []*PrintObject {
	out := make([]*PrintObject, 0, len(printObjectOrder))
	for _, code := range printObjectOrder {
		out = append(out, printObjects[code])
	}
	return out
}

// PrintObjectOrder is the object code of the order confirmation.
const PrintObjectOrder = "project_order"

// builtinOrderConfirmationCode is the built-in order confirmation template.
const builtinOrderConfirmationCode = "order_confirmation"

// OrderPrintDoc is the data of an order print template. Every value is a
// ready-to-print string taken from the order, its customer, its opportunity,
// its lines and its shipment plans; nothing else is available.
type OrderPrintDoc struct {
	PrintedAt string
	Order     OrderPrintHeader
	Customer  OrderPrintCustomer
	Project   OrderPrintProject
	Lines     []*OrderPrintLine
	Plans     []*OrderPrintPlan
}

type OrderPrintHeader struct {
	Code, Name, Status, OrderedAt, CustomerPO                 string
	ContactName, ContactPhone, ShippingAddress                string
	PaymentTerms, ShippingMethod, InvoiceType, PriceListName  string
	Currency, ExchangeRate, DepositRate, BalanceRate          string
	Quantity, GoodsQuantity, GiftQuantity, Amount, BaseAmount string
	FSCNote, ImportantNote, Remark                            string
}

type OrderPrintCustomer struct {
	Name, Code, Country, Address, ContactName, ContactPhone, ContactEmail string
}

type OrderPrintProject struct {
	Name, Code string
}

type OrderPrintLine struct {
	No, Type, CustomerPO, ProductCode, ProductName, Specification string
	Unit, Quantity, UnitPrice, Amount, Remark                     string
}

type OrderPrintPlan struct {
	Code, LineNo, ProductName, Quantity, PlannedShipAt, PlannedArrivalAt string
	ShippingMethod, SupplyType, Warehouse, ShippingAddress, Remark       string
}

func printDate(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("2006-01-02")
}

// BuildOrderPrintDoc loads one order the caller may read.
func BuildOrderPrintDoc(ctx context.Context, doer *user_model.User, projectID, orderID int64) (*OrderPrintDoc, error) {
	view, err := GetProjectOrderDetail(ctx, doer, projectID, orderID)
	if err != nil {
		return nil, err
	}
	o := view.ProjectOrder
	doc := &OrderPrintDoc{
		PrintedAt: time.Now().Format("2006-01-02 15:04"),
		Order: OrderPrintHeader{
			Code: o.OrderCode, Name: o.OrderName, Status: view.StatusLabel, OrderedAt: printDate(o.OrderedAt), CustomerPO: o.CustomerPO,
			ContactName: o.ContactName, ContactPhone: o.ContactPhone, ShippingAddress: o.ShippingAddress,
			PaymentTerms: o.PaymentTerms, ShippingMethod: o.ShippingMethod, InvoiceType: o.InvoiceType, PriceListName: o.PriceListName,
			Currency: o.Currency, ExchangeRate: view.ExchangeRateText, DepositRate: view.DepositRateText, BalanceRate: view.BalanceRateText,
			Quantity: strconv.FormatInt(o.Quantity, 10), GoodsQuantity: strconv.FormatInt(view.GoodsQuantity, 10), GiftQuantity: strconv.FormatInt(view.GiftQuantity, 10),
			Amount: view.AmountText, BaseAmount: view.BaseAmountText,
			FSCNote: o.FSCNote, ImportantNote: o.ImportantNote, Remark: o.Remark,
		},
		Customer: OrderPrintCustomer{Name: o.CustomerName},
	}
	if view.Project != nil {
		doc.Project = OrderPrintProject{Name: view.Project.ProjectName, Code: view.Project.ProjectCode}
	}
	if o.CustomerID > 0 {
		if c, err := odm_model.GetCustomerByID(ctx, o.CustomerID); err == nil && c != nil {
			if err := LoadCustomerDictionaryLabels(ctx, c); err != nil {
				return nil, err
			}
			doc.Customer = OrderPrintCustomer{Name: c.CustomerName, Code: c.CustomerCode, Country: c.DictionaryLabels["country"], Address: c.Address}
			// The customer contact printed on an order is the primary contact.
			if contact, err := odm_model.GetPrimaryCustomerContact(ctx, c.ID); err == nil && contact != nil {
				doc.Customer.ContactName, doc.Customer.ContactPhone, doc.Customer.ContactEmail = contact.Name, contact.Phone, contact.Email
			}
			if o.CustomerName != "" {
				doc.Customer.Name = o.CustomerName
			}
		}
	}
	for _, line := range view.Lines {
		doc.Lines = append(doc.Lines, &OrderPrintLine{
			No: strconv.FormatInt(int64(line.LineNo), 10), Type: line.TypeLabel, CustomerPO: line.CustomerPO,
			ProductCode: line.ProductCode, ProductName: line.ProductName, Specification: line.Specification, Unit: line.Unit,
			Quantity: strconv.FormatInt(line.Quantity, 10), UnitPrice: line.UnitPriceText, Amount: line.AmountText, Remark: line.Remark,
		})
	}
	for _, plan := range view.Plans {
		doc.Plans = append(doc.Plans, &OrderPrintPlan{
			Code: plan.PlanCode, LineNo: strconv.FormatInt(plan.LineNo, 10), ProductName: plan.ProductName,
			Quantity: strconv.FormatInt(plan.Quantity, 10), PlannedShipAt: printDate(plan.PlannedShipAt), PlannedArrivalAt: printDate(plan.PlannedArrivalAt),
			ShippingMethod: plan.ShippingMethod, SupplyType: plan.SupplyType, Warehouse: plan.Warehouse, ShippingAddress: plan.ShippingAddress, Remark: plan.Remark,
		})
	}
	return doc, nil
}

func sampleOrderPrintDoc() any {
	return &OrderPrintDoc{
		PrintedAt: "2026-12-02 10:00",
		Order: OrderPrintHeader{
			Code: "SO-2026-0001", Name: "示例订单", Status: "已确认", OrderedAt: "2026-12-01", CustomerPO: "PO-88001",
			ContactName: "张三", ContactPhone: "+86 138 0000 0000", ShippingAddress: "示例收货地址",
			PaymentTerms: "30% 预付，70% 发货前付清", ShippingMethod: "海运", InvoiceType: "增值税专用发票", PriceListName: "2026 标准价",
			Currency: "USD", ExchangeRate: "7.100000", DepositRate: "30.00", BalanceRate: "70.00",
			Quantity: "1200", GoodsQuantity: "1000", GiftQuantity: "200", Amount: "12,000.00", BaseAmount: "85,200.00",
			FSCNote: "FSC 认证纸张", ImportantNote: "请按样品色号生产", Remark: "示例备注",
		},
		Customer: OrderPrintCustomer{Name: "示例客户有限公司", Code: "C0001", Country: "美国", Address: "示例客户地址",
			ContactName: "John", ContactPhone: "+1 555 0100", ContactEmail: "john@example.com"},
		Project: OrderPrintProject{Name: "示例机会点", Code: "P-2026-001"},
		Lines: []*OrderPrintLine{
			{No: "1", Type: "商品", CustomerPO: "PO-88001", ProductCode: "PRD-001", ProductName: "示例产品", Specification: "500ml", Unit: "件", Quantity: "1000", UnitPrice: "12.0000", Amount: "12,000.00"},
			{No: "2", Type: "赠品", ProductCode: "PRD-002", ProductName: "示例赠品", Unit: "件", Quantity: "200", UnitPrice: "0.0000", Amount: "0.00"},
		},
		Plans: []*OrderPrintPlan{
			{Code: "SP-0001", LineNo: "1", ProductName: "示例产品", Quantity: "1000", PlannedShipAt: "2027-01-10", PlannedArrivalAt: "2027-02-10", ShippingMethod: "海运", Warehouse: "成品仓"},
		},
	}
}

func init() {
	registerPrintObject(&PrintObject{
		Code: PrintObjectOrder,
		Name: "订单",
		Fields: []PrintField{
			{".PrintedAt", "打印时间"},
			{".Order.Code", "订单编号"}, {".Order.Name", "订单名称"}, {".Order.Status", "订单状态"}, {".Order.OrderedAt", "下单日期"},
			{".Order.CustomerPO", "客户 PO"}, {".Order.ContactName", "订单联系人"}, {".Order.ContactPhone", "联系电话"},
			{".Order.ShippingAddress", "收货地址"}, {".Order.PaymentTerms", "付款条件"}, {".Order.ShippingMethod", "运输方式"},
			{".Order.InvoiceType", "发票类型"}, {".Order.PriceListName", "价格表"}, {".Order.Currency", "币种"},
			{".Order.ExchangeRate", "汇率"}, {".Order.DepositRate", "定金比例（%）"}, {".Order.BalanceRate", "尾款比例（%）"},
			{".Order.Quantity", "订单数量"}, {".Order.GoodsQuantity", "商品数量"}, {".Order.GiftQuantity", "赠品数量"},
			{".Order.Amount", "订单金额（订单币种）"}, {".Order.BaseAmount", "订单金额（人民币）"},
			{".Order.FSCNote", "FSC 说明"}, {".Order.ImportantNote", "重要说明"}, {".Order.Remark", "备注"},
			{".Customer.Name", "客户名称"}, {".Customer.Code", "客户编码"}, {".Customer.Country", "国家 / 地区"},
			{".Customer.Address", "客户地址"}, {".Customer.ContactName", "客户主联系人"}, {".Customer.ContactPhone", "客户主联系人电话"},
			{".Customer.ContactEmail", "客户主联系人邮箱"}, {".Project.Name", "机会点名称"}, {".Project.Code", "机会点编号"},
			{"range .Lines：.No .Type .CustomerPO .ProductCode .ProductName .Specification .Unit .Quantity .UnitPrice .Amount .Remark", "订单明细"},
			{"range .Plans：.Code .LineNo .ProductName .Quantity .PlannedShipAt .PlannedArrivalAt .ShippingMethod .SupplyType .Warehouse .ShippingAddress .Remark", "发货计划"},
		},
		Sample: sampleOrderPrintDoc,
	})
}

// ---- template source ----

var printActionPattern = regexp.MustCompile(`(?s)\{\{.*?\}\}`)

var printPolicy = func() *bluemonday.Policy {
	p := bluemonday.UGCPolicy()
	p.AllowAttrs("style", "class").Globally()
	p.AllowAttrs("colspan", "rowspan", "width", "align", "valign").OnElements("td", "th", "col", "colgroup", "table")
	p.AllowElements("style", "section", "header", "footer", "colgroup", "col")
	// <style> only: the print page is served with a CSP that forbids every
	// script and every external load, and the preview frame is sandboxed.
	p.AllowUnsafe(true)
	return p
}()

// SanitizePrintTemplate removes scripts, event handlers and other unsafe HTML
// from a template source while keeping the template actions unchanged.
func SanitizePrintTemplate(src string) string {
	actions := make([]string, 0)
	protected := printActionPattern.ReplaceAllStringFunc(src, func(action string) string {
		actions = append(actions, action)
		return "ODMPRINTACTION" + strconv.Itoa(len(actions)-1) + "X"
	})
	clean := printPolicy.Sanitize(protected)
	for i := len(actions) - 1; i >= 0; i-- {
		clean = strings.ReplaceAll(clean, "ODMPRINTACTION"+strconv.Itoa(i)+"X", actions[i])
	}
	return clean
}

func parsePrintTemplate(src string) (*template.Template, error) {
	return template.New("print").Option("missingkey=error").Parse(src)
}

// RenderPrintTemplate renders a template source with an object's document.
func RenderPrintTemplate(src string, doc any) (template.HTML, error) {
	tpl, err := parsePrintTemplate(src)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := tpl.Execute(&buf, doc); err != nil {
		return "", err
	}
	return template.HTML(buf.String()), nil //nolint:gosec // html/template output
}

// PrintTemplateInput is the editor form of a print template.
type PrintTemplateInput struct {
	ObjectType string
	Code       string
	Name       string
	Content    string
	IsDefault  bool
}

var printTemplateCodePattern = regexp.MustCompile(`^[a-z0-9_\-]{2,64}$`)

func (in *PrintTemplateInput) validate() error {
	in.Code = strings.TrimSpace(in.Code)
	in.Name = strings.TrimSpace(in.Name)
	if GetPrintObject(in.ObjectType) == nil {
		return errors.New("请选择打印对象")
	}
	if !printTemplateCodePattern.MatchString(in.Code) {
		return errors.New("模板编码只能使用 2-64 位小写字母、数字、下划线或短横线")
	}
	if in.Name == "" {
		return errors.New("请填写模板名称")
	}
	if strings.TrimSpace(in.Content) == "" {
		return errors.New("请填写模板内容")
	}
	if len(in.Content) > 200<<10 {
		return errors.New("模板内容不能超过 200 KB")
	}
	in.Content = SanitizePrintTemplate(in.Content)
	if _, err := parsePrintTemplate(in.Content); err != nil {
		return fmt.Errorf("模板语法错误：%v", err)
	}
	if _, err := RenderPrintTemplate(in.Content, GetPrintObject(in.ObjectType).Sample()); err != nil {
		return fmt.Errorf("模板使用了不存在的字段或写法有误：%v", err)
	}
	return nil
}

func clearOtherDefaults(ctx context.Context, objectType string, keepID int64) error {
	_, err := db.GetEngine(ctx).Where("object_type = ? AND id <> ?", objectType, keepID).Cols("is_default").
		Update(&odm_model.PrintTemplate{IsDefault: false})
	return err
}

// SavePrintTemplate creates (id 0) or updates a template. The source is
// sanitized and must render the object's sample data.
func SavePrintTemplate(ctx context.Context, doer *user_model.User, id int64, in PrintTemplateInput) (*odm_model.PrintTemplate, error) {
	if err := in.validate(); err != nil {
		return nil, err
	}
	var saved *odm_model.PrintTemplate
	err := db.WithTx(ctx, func(ctx context.Context) error {
		other, err := odm_model.GetPrintTemplateByCode(ctx, in.Code)
		if err != nil {
			return err
		}
		if other != nil && other.ID != id {
			return errors.New("模板编码已经存在")
		}
		if id == 0 {
			saved = &odm_model.PrintTemplate{ObjectType: in.ObjectType, Code: in.Code, Name: in.Name, Content: in.Content,
				Paper: "A4", IsDefault: in.IsDefault, Status: "enabled", CreatedBy: doer.ID, UpdatedBy: doer.ID}
			if _, err := db.GetEngine(ctx).Insert(saved); err != nil {
				return err
			}
		} else {
			saved, err = odm_model.GetPrintTemplateByID(ctx, id)
			if err != nil {
				return err
			}
			if saved.ObjectType != in.ObjectType {
				return errors.New("模板的打印对象不能修改")
			}
			saved.Code, saved.Name, saved.Content, saved.IsDefault, saved.UpdatedBy = in.Code, in.Name, in.Content, in.IsDefault, doer.ID
			if _, err := db.GetEngine(ctx).ID(id).Cols("code", "name", "content", "is_default", "updated_by").Update(saved); err != nil {
				return err
			}
		}
		if saved.IsDefault {
			return clearOtherDefaults(ctx, saved.ObjectType, saved.ID)
		}
		return nil
	})
	return saved, err
}

// SetPrintTemplateStatus enables or disables a template.
func SetPrintTemplateStatus(ctx context.Context, doer *user_model.User, id int64, status string) error {
	if status != "enabled" && status != "disabled" {
		return errors.New("状态无效")
	}
	if _, err := odm_model.GetPrintTemplateByID(ctx, id); err != nil {
		return err
	}
	_, err := db.GetEngine(ctx).ID(id).Cols("status", "updated_by").Update(&odm_model.PrintTemplate{Status: status, UpdatedBy: doer.ID})
	return err
}

// DeletePrintTemplate deletes a template; the built-in order confirmation
// can only be disabled, so the order always has a template to start from.
func DeletePrintTemplate(ctx context.Context, id int64) error {
	item, err := odm_model.GetPrintTemplateByID(ctx, id)
	if err != nil {
		return err
	}
	if item.Code == builtinOrderConfirmationCode {
		return errors.New("内置模板不能删除，可以停用或修改")
	}
	_, err = db.GetEngine(ctx).ID(id).Delete(new(odm_model.PrintTemplate))
	return err
}

// PickPrintTemplate returns the enabled template to print an object with:
// the requested one, otherwise the default, otherwise the first enabled.
func PickPrintTemplate(ctx context.Context, objectType string, id int64) (*odm_model.PrintTemplate, []*odm_model.PrintTemplate, error) {
	items, err := odm_model.ListEnabledPrintTemplates(ctx, objectType)
	if err != nil {
		return nil, nil, err
	}
	if len(items) == 0 {
		return nil, items, errors.New("没有可用的打印模板，请联系管理员在「打印模板」中启用")
	}
	for _, item := range items {
		if item.ID == id {
			return item, items, nil
		}
	}
	return items[0], items, nil
}

// InitializeBuiltinPrintTemplates inserts the built-in order confirmation
// template once. An existing template with the code is never overwritten.
func InitializeBuiltinPrintTemplates(ctx context.Context) error {
	existing, err := odm_model.GetPrintTemplateByCode(ctx, builtinOrderConfirmationCode)
	if err != nil {
		log.Error("读取内置打印模板失败：%v", err)
		return nil
	}
	if existing != nil {
		return nil
	}
	item := &odm_model.PrintTemplate{
		ObjectType: PrintObjectOrder, Code: builtinOrderConfirmationCode, Name: "订单确认单",
		Content: SanitizePrintTemplate(builtinOrderConfirmationTemplate), Paper: "A4", IsDefault: true, Status: "enabled",
	}
	if _, err := db.GetEngine(ctx).Insert(item); err != nil {
		log.Error("写入内置打印模板失败：%v", err)
	}
	return nil
}
