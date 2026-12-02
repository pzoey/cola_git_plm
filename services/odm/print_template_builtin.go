// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

// builtinOrderConfirmationTemplate is the starting order confirmation. It only
// prints what the order itself holds: the order header, the customer, the
// opportunity, the lines, the amounts and the shipment plans. Empty values
// are left out.
const builtinOrderConfirmationTemplate = `<style>
.oc{font-size:12px;color:#222;line-height:1.5}
.oc h1{margin:0 0 4px;font-size:20px;text-align:center;letter-spacing:4px}
.oc .oc-sub{margin:0 0 12px;text-align:center;color:#555}
.oc h2{margin:14px 0 6px;padding-bottom:3px;border-bottom:1px solid #999;font-size:13px}
.oc table{width:100%;border-collapse:collapse}
.oc .oc-kv td{padding:3px 6px;vertical-align:top}
.oc .oc-kv td.k{width:16%;color:#555;white-space:nowrap}
.oc .oc-grid th,.oc .oc-grid td{padding:4px 6px;border:1px solid #999;text-align:left;vertical-align:top}
.oc .oc-grid th{background:#f2f2f2;font-weight:600}
.oc .num{text-align:right;white-space:nowrap}
.oc .oc-total td{font-weight:600}
.oc .oc-note{margin:4px 0;white-space:pre-wrap}
.oc .oc-sign{margin-top:28px}
.oc .oc-sign td{padding:6px;width:50%}
</style>
<div class="oc">
<h1>订单确认单</h1>
<p class="oc-sub">订单编号 {{.Order.Code}}{{if .Order.OrderedAt}} · 下单日期 {{.Order.OrderedAt}}{{end}}{{if .Order.CustomerPO}} · 客户 PO {{.Order.CustomerPO}}{{end}}</p>

<h2>客户</h2>
<table class="oc-kv">
<tr><td class="k">客户名称</td><td>{{.Customer.Name}}{{if .Customer.Code}}（{{.Customer.Code}}）{{end}}</td><td class="k">国家 / 地区</td><td>{{.Customer.Country}}</td></tr>
{{if .Customer.Address}}<tr><td class="k">客户地址</td><td colspan="3">{{.Customer.Address}}</td></tr>{{end}}
<tr><td class="k">订单联系人</td><td>{{if .Order.ContactName}}{{.Order.ContactName}}{{else}}{{.Customer.ContactName}}{{end}}</td><td class="k">联系电话</td><td>{{if .Order.ContactPhone}}{{.Order.ContactPhone}}{{else}}{{.Customer.ContactPhone}}{{end}}</td></tr>
{{if .Customer.ContactEmail}}<tr><td class="k">联系邮箱</td><td colspan="3">{{.Customer.ContactEmail}}</td></tr>{{end}}
{{if .Order.ShippingAddress}}<tr><td class="k">收货地址</td><td colspan="3">{{.Order.ShippingAddress}}</td></tr>{{end}}
</table>

<h2>订单信息</h2>
<table class="oc-kv">
<tr><td class="k">订单名称</td><td>{{.Order.Name}}</td><td class="k">机会点</td><td>{{.Project.Name}}{{if .Project.Code}}（{{.Project.Code}}）{{end}}</td></tr>
<tr><td class="k">币种</td><td>{{.Order.Currency}}{{if and .Order.ExchangeRate (ne .Order.Currency "CNY")}}（汇率 {{.Order.ExchangeRate}}）{{end}}</td><td class="k">付款条件</td><td>{{.Order.PaymentTerms}}</td></tr>
<tr><td class="k">定金 / 尾款</td><td>{{.Order.DepositRate}}% / {{.Order.BalanceRate}}%</td><td class="k">运输方式</td><td>{{.Order.ShippingMethod}}</td></tr>
{{if or .Order.InvoiceType .Order.PriceListName}}<tr><td class="k">发票类型</td><td>{{.Order.InvoiceType}}</td><td class="k">价格表</td><td>{{.Order.PriceListName}}</td></tr>{{end}}
</table>

<h2>订单明细</h2>
<table class="oc-grid">
<thead><tr><th>行号</th><th>类型</th><th>产品编码</th><th>产品名称</th><th>规格</th><th>单位</th><th class="num">数量</th><th class="num">单价（{{.Order.Currency}}）</th><th class="num">金额（{{.Order.Currency}}）</th><th>备注</th></tr></thead>
<tbody>
{{range .Lines}}<tr><td>{{.No}}</td><td>{{.Type}}</td><td>{{.ProductCode}}</td><td>{{.ProductName}}</td><td>{{.Specification}}</td><td>{{.Unit}}</td><td class="num">{{.Quantity}}</td><td class="num">{{.UnitPrice}}</td><td class="num">{{.Amount}}</td><td>{{.Remark}}</td></tr>
{{end}}<tr class="oc-total"><td colspan="6">合计</td><td class="num">{{.Order.Quantity}}</td><td></td><td class="num">{{.Order.Amount}}</td><td></td></tr>
</tbody>
</table>
{{if and .Order.BaseAmount (ne .Order.Currency "CNY")}}<p class="oc-note">折合人民币：{{.Order.BaseAmount}}</p>{{end}}

{{if .Plans}}
<h2>发货计划</h2>
<table class="oc-grid">
<thead><tr><th>计划编号</th><th>明细行</th><th>产品</th><th class="num">数量</th><th>计划发货</th><th>预计到货</th><th>运输方式</th><th>收货地址</th></tr></thead>
<tbody>
{{range .Plans}}<tr><td>{{.Code}}</td><td>{{.LineNo}}</td><td>{{.ProductName}}</td><td class="num">{{.Quantity}}</td><td>{{.PlannedShipAt}}</td><td>{{.PlannedArrivalAt}}</td><td>{{.ShippingMethod}}</td><td>{{.ShippingAddress}}</td></tr>
{{end}}</tbody>
</table>
{{end}}

{{if or .Order.FSCNote .Order.ImportantNote .Order.Remark}}
<h2>说明</h2>
{{if .Order.ImportantNote}}<p class="oc-note">重要说明：{{.Order.ImportantNote}}</p>{{end}}
{{if .Order.FSCNote}}<p class="oc-note">FSC 说明：{{.Order.FSCNote}}</p>{{end}}
{{if .Order.Remark}}<p class="oc-note">备注：{{.Order.Remark}}</p>{{end}}
{{end}}

<table class="oc-sign"><tr><td>客户确认（签字 / 盖章）：</td><td>日期：</td></tr></table>
</div>
`
