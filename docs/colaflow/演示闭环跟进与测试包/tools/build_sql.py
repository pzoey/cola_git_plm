#!/usr/bin/env python3
"""Generate SQLite/MySQL data preparation SQL and portable QA case catalog.

This is an offline generator; it never connects to a business database.
Only verified current master-data columns are written. Git/user/engineering
objects are created through the application, never forged by INSERT.
"""
import argparse
import json
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]


def lit(v):
    if isinstance(v, bool):
        return '1' if v else '0'
    if isinstance(v, (int, float)):
        return str(v)
    if v is None:
        return 'NULL'
    # Backslashes are rejected: literals have identical meaning in both dialects.
    if '\\' in str(v) or '\x00' in str(v):
        raise ValueError('Profile/data text must not contain backslashes or NUL')
    return "'" + str(v).replace("'", "''") + "'"


def validate(p):
    if p['mode'] != 'demo':
        raise ValueError('This package writes fictional demo data only. Use an approved client import profile/process for production.')
    if not re.fullmatch(r'[A-Z][A-Z0-9]{2,15}', p['code_prefix']):
        raise ValueError('code_prefix: 3-16 uppercase letters/digits')
    if not re.fullmatch(r'[a-z][a-z0-9_]{2,20}_', p['attribute_prefix']):
        raise ValueError('attribute_prefix: lowercase and trailing underscore')
    for key in ('product_code', 'derived_product_code', 'project_code', 'order_code', 'release_tag'):
        if not p[key].startswith(p['code_prefix'] + '-') or len(p[key]) > 64:
            raise ValueError('Codes must belong to this profile namespace: ' + key)
    if len(set(p['role_users'].values())) != len(p['role_users']):
        raise ValueError('Use separate demo role accounts to test permissions')
    if p['role_users']['admin'] != p['admin_username']:
        raise ValueError('admin_username and role_users.admin must match')
    for v in p['role_users'].values():
        if not re.fullmatch(r'[a-zA-Z0-9_-]{1,40}', v):
            raise ValueError('Invalid username')
    if not re.fullmatch(r'[0-9a-f]{40}', p['source_commit']):
        raise ValueError('source_commit must identify the checked source')


def data(p):
    c, a = p['code_prefix'], p['attribute_prefix']
    return [
        ('odm_category', 'code', [
            dict(code=c+'-CAT-PROD', name='演示彩妆成品', category_type='product', description='演示产品分类', status='enabled'),
            dict(code=c+'-CAT-RAW', name='演示原料', category_type='material', description='演示原料分类', status='enabled'),
            dict(code=c+'-CAT-PACK', name='演示包材', category_type='material', description='演示包材分类', status='enabled')]),
        ('odm_supplier', 'supplier_code', [
            dict(supplier_code=c+'-SUP-RAW', supplier_name='演示原料供应商', status='enabled', remark='虚构演示供应商'),
            dict(supplier_code=c+'-SUP-PACK', supplier_name='演示包材供应商', status='enabled', remark='虚构演示供应商')]),
        ('odm_customer', 'customer_code', [
            dict(customer_code=c+'-CUST-001', customer_name=p['customer_name'], country='中国', contact_name='演示联系人甲', contact_phone='', contact_email='buyer1@example.invalid', address='演示地址', status='enabled', remark='虚构数据；禁止发送外部消息'),
            dict(customer_code=c+'-CUST-002', customer_name=p['second_customer_name'], country='中国', contact_name='演示联系人乙', contact_phone='', contact_email='buyer2@example.invalid', address='演示地址', status='enabled', remark='虚构数据；用于跨客户校验')]),
        ('odm_attribute', 'attribute_code', [
            dict(attribute_code=a+'brand', attribute_name='品牌（演示）', data_type='text', description='产品级文本属性', unit='', options_json='', default_value='', validation_json='{"max_length":60}', status='enabled', created_by={'user':p['admin_username']}),
            dict(attribute_code=a+'net_weight', attribute_name='净含量（演示）', data_type='number', description='版本级净含量', unit='g', options_json='', default_value='', validation_json='{"min_value":"0.1","max_value":"100","decimal_places":2}', status='enabled', created_by={'user':p['admin_username']}),
            dict(attribute_code=a+'grade', attribute_name='等级（演示）', data_type='text', description='物料级文本属性', unit='', options_json='', default_value='', validation_json='{"max_length":60}', status='enabled', created_by={'user':p['admin_username']})]),
        ('odm_material', 'material_code', [
            material(c,'BULK','半成品膏体','RAW','RAW','g','常温避光，演示级', 'enabled'),
            material(c,'TUBE','标准口红管','PACK','PACK','pcs','标准管体，演示级', 'enabled'),
            material(c,'BOX','外包装盒','PACK','PACK','pcs','单支纸盒，演示级', 'enabled'),
            material(c,'LABEL','批次标签','PACK','PACK','pcs','合规批次标签，演示级', 'enabled'),
            material(c,'TUBE2','替代口红管','PACK','PACK','pcs','备选管体，演示级', 'enabled'),
            material(c,'DISABLED','已停用测试包材','PACK','PACK','pcs','仅用于停用校验', 'disabled')])
    ]


def material(c, code, name, cat, sup, unit, spec, status):
    return dict(material_code=c+'-M-'+code, material_name=name+'（演示）',
                category_id={'table':'odm_category','key':'code','value':c+'-CAT-'+cat},
                specification=spec, unit=unit,
                supplier_id={'table':'odm_supplier','key':'supplier_code','value':c+'-SUP-'+sup},
                supplier_material_code='DEMO-'+code, brand='演示', shelf_life_days=0,
                purchase_price=0, currency='CNY', min_purchase_qty=0,
                storage_condition='按演示要求保存', status=status, remark='虚构演示物料，不含真实报价')


def expr(v):
    if not isinstance(v, dict):
        return lit(v)
    if 'user' in v:
        return '(SELECT id FROM `user` WHERE lower_name='+lit(v['user'].lower())+')'
    return '(SELECT id FROM `'+v['table']+'` WHERE `'+v['key']+'`='+lit(v['value'])+')'


def config_rows(p):
    c,a=p['code_prefix'],p['attribute_prefix']
    return [
        dict(category_id={'table':'odm_category','key':'code','value':c+'-CAT-PROD'}, attribute_id={'table':'odm_attribute','key':'attribute_code','value':a+'brand'}, value_scope='product', required=1, visible=1, editable=1, sort_order=10),
        dict(category_id={'table':'odm_category','key':'code','value':c+'-CAT-PROD'}, attribute_id={'table':'odm_attribute','key':'attribute_code','value':a+'net_weight'}, value_scope='version', required=1, visible=1, editable=1, sort_order=20),
        dict(category_id={'table':'odm_category','key':'code','value':c+'-CAT-RAW'}, attribute_id={'table':'odm_attribute','key':'attribute_code','value':a+'grade'}, value_scope='material', required=0, visible=1, editable=1, sort_order=10)
    ]


def table_specs(p):
    specs={table: ['id']+list(rows[0])+['created_at','updated_at'] for table,key,rows in data(p)}
    specs['odm_category_attribute']=['id']+list(config_rows(p)[0])+['created_at','updated_at']
    specs['user']=['id','lower_name','is_active','is_admin','prohibit_login','type']
    return specs


def schema_pred(dialect, table, cols):
    names=','.join(lit(x) for x in cols)
    if dialect=='sqlite':
        return '(SELECT COUNT(DISTINCT name) FROM pragma_table_info('+lit(table)+') WHERE name IN ('+names+'))='+str(len(cols))
    return '(SELECT COUNT(DISTINCT column_name) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='+lit(table)+' AND column_name IN ('+names+'))='+str(len(cols))


def guard(label, predicate):
    return 'INSERT INTO `_cg_demo_guard` (`check_name`,`ok`) SELECT '+lit(label)+', CASE WHEN '+predicate+' THEN 1 ELSE 0 END;'


def where_key(table, key, row):
    return '`'+key+'`='+expr(row[key])


def same_values(row):
    return ' AND '.join('COALESCE(`'+k+'`,\'\') = '+expr(v) for k,v in row.items())


def insert_row(table, row, exists):
    names=list(row)+['created_at','updated_at']
    vals=[expr(v) for v in row.values()]+['CURRENT_TIMESTAMP','CURRENT_TIMESTAMP']
    return 'INSERT INTO `'+table+'` ('+','.join('`'+k+'`' for k in names)+')\nSELECT '+','.join(vals)+'\nWHERE NOT EXISTS (SELECT 1 FROM `'+table+'` WHERE '+exists+');'


def seed_sql(p,dialect):
    lines=['-- Generated offline by tools/build_sql.py; schema baseline '+p['source_commit'],
           '-- FICTIONAL DEMO MASTER DATA ONLY; no users/repositories/branches/commits/approvals inserted.',
           '-- Stop the application while seeding. Use sqlite3 -bail or mysql batch WITHOUT --force.',
           '-- Any SQL error: stop, disconnect/ROLLBACK, do not continue the remaining statements.',
           '-- Existing matching codes are never overwritten; mismatched values abort this batch.',
           '-- MySQL requires 8.0.16+ (enforced CHECK) and InnoDB business tables.' if dialect=='mysql' else '-- Requires SQLite 3.16+ pragma table functions. Run against a backup/demo database.',
           'SET NAMES utf8mb4;' if dialect=='mysql' else 'PRAGMA foreign_keys=ON;',
           'CREATE TEMPORARY TABLE `_cg_demo_guard` (`check_name` VARCHAR(100) PRIMARY KEY,`ok` INTEGER NOT NULL CHECK (`ok`=1)) ENGINE=InnoDB;' if dialect=='mysql' else 'CREATE TEMP TABLE `_cg_demo_guard` (`check_name` TEXT PRIMARY KEY,`ok` INTEGER NOT NULL CHECK (`ok`=1));',
           'START TRANSACTION;' if dialect=='mysql' else 'BEGIN IMMEDIATE;']
    for t,cols in table_specs(p).items():
        lines.append(guard('schema_'+t, schema_pred(dialect,t,cols)))
    if dialect=='mysql':
        tables=','.join(lit(t) for t in table_specs(p))
        lines.append(guard('all_tables_innodb', '(SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name IN ('+tables+") AND engine='InnoDB')="+str(len(table_specs(p)))))
    admin=p['admin_username'].lower()
    lines.append(guard('active_admin', '(SELECT COUNT(*) FROM `user` WHERE lower_name='+lit(admin)+' AND is_admin=1 AND is_active=1 AND prohibit_login=0 AND type=0)=1'))
    for table,key,rows in data(p):
        lines.append('\n-- '+table)
        for i,row in enumerate(rows):
            pred=where_key(table,key,row)
            lines.append(guard('collision_'+table+'_'+str(i), 'NOT EXISTS (SELECT 1 FROM `'+table+'` WHERE '+pred+' AND NOT ('+same_values(row)+'))'))
            # Referenced parent rows must resolve exactly once, never silently become NULL.
            for k,v in row.items():
                if isinstance(v,dict):
                    lines.append(guard('reference_'+table+'_'+str(i)+'_'+k, expr(v)+' IS NOT NULL'))
            lines.append(insert_row(table,row,pred))
            lines.append(guard('exact_'+table+'_'+str(i), '(SELECT COUNT(*) FROM `'+table+'` WHERE '+pred+' AND '+same_values(row)+')=1'))
    for i,row in enumerate(config_rows(p)):
        pred='`category_id`='+expr(row['category_id'])+' AND `attribute_id`='+expr(row['attribute_id'])
        lines.append(guard('collision_category_attribute_'+str(i), 'NOT EXISTS (SELECT 1 FROM `odm_category_attribute` WHERE '+pred+' AND NOT ('+same_values(row)+'))'))
        lines.append(insert_row('odm_category_attribute',row,pred))
        lines.append(guard('exact_category_attribute_'+str(i), '(SELECT COUNT(*) FROM `odm_category_attribute` WHERE '+pred+' AND '+same_values(row)+')=1'))
    lines+=['COMMIT;',"SELECT 'MASTER_DATA_PREPARED' AS result, "+lit(p['profile_id'])+' AS profile_id;',
            '-- This result confirms the seed transaction only. It is NOT a business/test pass.']
    return '\n'.join(lines)+'\n'


def preflight_sql(p,dialect):
    lines=['-- READ ONLY: every schema check must return READY before executing 02_seed_master_data.sql.']
    for t,cols in table_specs(p).items():
        lines.append('SELECT '+lit('SCHEMA:'+t)+" AS check_id, CASE WHEN "+schema_pred(dialect,t,cols)+" THEN 'READY' ELSE 'BLOCKED_SCHEMA' END AS result;")
    lines.append('-- Admin existence is also enforced inside the seed transaction.')
    return '\n'.join(lines)+'\n'


def check_sql(p,dialect):
    c=p['code_prefix']; pc=lit(p['product_code']); oc=lit(p['order_code']); pj=lit(p['project_code']); tag=lit(p['release_tag'])
    lines=['-- READ ONLY, current schema checks. PASS_DB is evidence of this DB invariant ONLY.',
           '-- It never proves UI/permissions/Git files/approval correctness. Missing subject => BLOCKED_DATA.',
           '-- Schema changes require review/regeneration; an SQL error is BLOCKED_SCHEMA, never PASS.']
    def emit(cid,scope,violation,explanation):
        lines.append('SELECT '+lit(cid)+' AS check_id, CASE WHEN NOT ('+scope+") THEN 'BLOCKED_DATA' WHEN ("+violation+") THEN 'FAIL' ELSE 'PASS_DB' END AS result, "+lit(explanation)+' AS meaning;')
    for table,key,rows in data(p):
        codes=','.join(lit(r[key]) for r in rows)
        emit('DB-MD-'+table,'1=1','(SELECT COUNT(*) FROM `'+table+'` WHERE `'+key+'` IN ('+codes+'))<>'+str(len(rows)), '仅核对本配置编码数量；精确值由02脚本逐行核对')
    scope='(SELECT COUNT(*) FROM odm_product WHERE product_code='+pc+')=1'
    emit('DB-PROD-01',scope,'NOT EXISTS (SELECT 1 FROM odm_product p JOIN repository r ON r.id=p.repo_id JOIN odm_product_version v ON v.product_id=p.id JOIN branch b ON b.id=v.branch_id AND b.repo_id=r.id AND b.name=v.branch_name WHERE p.product_code='+pc+' AND b.is_deleted=0)', '产品、仓库、版本和Branch数据库映射存在；Git磁盘仍需另核')
    completed="(SELECT COUNT(*) FROM odm_commit_workspace w JOIN odm_product p ON p.id=w.product_id WHERE p.product_code="+pc+" AND w.status='completed')>0"
    emit('DB-COMMIT-01',completed,"EXISTS (SELECT 1 FROM odm_commit_workspace w JOIN odm_product p ON p.id=w.product_id WHERE p.product_code="+pc+" AND w.status='completed' AND (w.commit_sha IS NULL OR LENGTH(w.commit_sha) NOT IN (40,64)))",'完成工作区均有SHA；不证明SHA真实存在或内容已审批')
    bscope="(SELECT COUNT(*) FROM odm_bom_update_record b JOIN odm_product_version v ON v.id=b.product_version_id JOIN odm_product p ON p.id=v.product_id WHERE p.product_code="+pc+" AND b.update_status='committed')>0"
    emit('DB-BOM-01',bscope,"EXISTS (SELECT 1 FROM odm_bom_update_record b JOIN odm_product_version v ON v.id=b.product_version_id JOIN odm_product p ON p.id=v.product_id WHERE p.product_code="+pc+" AND b.update_status='committed' AND NOT EXISTS (SELECT 1 FROM odm_commit_workspace w WHERE w.product_version_id=b.product_version_id AND w.commit_sha=b.commit_sha AND w.status='completed'))", '已提交BOM能找到同版本同SHA的完成工作区；具体Workspace批次隔离另测CONS-01')
    v1='(SELECT v.id FROM odm_product_version v JOIN odm_product p ON p.id=v.product_id WHERE p.product_code='+pc+" AND v.version_code='V1')"
    final_bad='(SELECT COUNT(*) FROM odm_bom b WHERE b.product_version_id='+v1+')<>3'
    for material_code,qty in [('BULK','3.7'),('TUBE','1'),('LABEL','1')]:
        final_bad+=' OR NOT EXISTS (SELECT 1 FROM odm_bom b JOIN odm_material m ON m.id=b.material_id WHERE b.product_version_id='+v1+' AND m.material_code='+lit(c+'-M-'+material_code)+' AND CAST(b.quantity AS DECIMAL(18,6))='+qty+')'
    emit('DB-BOM-FINAL',scope+' AND '+v1+' IS NOT NULL AND EXISTS(SELECT 1 FROM odm_product_release r WHERE r.product_version_id='+v1+' AND r.git_tag='+tag+" AND r.release_status='released')",final_bad,'仅在全部正向案例结束核对：当前V1研发BOM应3.7g/管体1/标签1，盒已删除；发布BOM仍需独立核对3.6')
    rs="(SELECT COUNT(*) FROM odm_product_release r JOIN odm_product_version v ON v.id=r.product_version_id JOIN odm_product p ON p.id=v.product_id WHERE p.product_code="+pc+" AND r.git_tag="+tag+" AND r.release_status='released')=1"
    emit('DB-REL-01',rs,"EXISTS (SELECT 1 FROM odm_product_release r JOIN odm_product_version v ON v.id=r.product_version_id JOIN odm_product p ON p.id=v.product_id WHERE p.product_code="+pc+" AND r.git_tag="+tag+" AND (LENGTH(r.commit_sha) NOT IN (40,64) OR r.bom_snapshot IS NULL OR LENGTH(r.bom_snapshot)<3))", '正式发布有SHA和非空BOM快照；Tag真实目标及快照内容仍需页面/Git核对')
    emit('DB-REL-02',rs,'EXISTS (SELECT 1 FROM odm_product_version v JOIN odm_product p ON p.id=v.product_id WHERE p.product_code='+pc+' AND v.active_release_id<>0)', '全部发版审批/拒绝/撤回测试结束后无遗留版本锁')
    v2scope='(SELECT COUNT(*) FROM odm_product_version v JOIN odm_product p ON p.id=v.product_id WHERE p.product_code='+pc+" AND v.version_code='V2')=1"
    emit('DB-UPGRADE-01',v2scope,'NOT EXISTS (SELECT 1 FROM odm_product_version v JOIN odm_product p ON p.id=v.product_id JOIN odm_product_release r ON r.id=v.source_release_id WHERE p.product_code='+pc+" AND v.version_code='V2' AND r.repo_id=p.repo_id AND r.git_tag="+tag+" AND r.release_status='released')",'V2的来源Release属于同一仓库；初始Git起点和发布BOM3.6需在创建当时另核')
    dc=lit(p['derived_product_code'])
    emit('DB-DERIVE-01','(SELECT COUNT(*) FROM odm_product WHERE product_code='+dc+')=1','NOT EXISTS (SELECT 1 FROM odm_product d JOIN odm_product s ON s.id=d.source_product_id JOIN odm_product_release r ON r.id=d.source_release_id WHERE d.product_code='+dc+' AND s.product_code='+pc+' AND d.repo_id<>s.repo_id AND r.repo_id=s.repo_id AND d.source_commit_sha=r.commit_sha AND d.source_git_tag=r.git_tag AND r.git_tag='+tag+" AND r.release_status='released')",'派生使用独立Repository并保存来源Product/Release/Tag/SHA；Git磁盘和复制BOM另核')
    os='(SELECT COUNT(*) FROM odm_project_order o JOIN odm_project p ON p.id=o.project_id WHERE p.project_code='+pj+' AND o.order_code='+oc+')=1'
    emit('DB-ORDER-01',os,'EXISTS (SELECT 1 FROM odm_project_order o JOIN odm_project p ON p.id=o.project_id WHERE p.project_code='+pj+' AND o.order_code='+oc+' AND (o.quantity<>5000 OR o.amount_fen<>1000000 OR COALESCE((SELECT SUM(d.quantity) FROM odm_project_order_delivery d WHERE d.order_id=o.id),0)<>5000 OR COALESCE((SELECT SUM(x.amount_fen) FROM odm_project_order_payment x WHERE x.order_id=o.id),0)<>1000000))', '订单5000件/10000元；交付3000+2000，收款6000+4000；不证明交付基线绑定')
    lines.append('-- Inspect real identifiers for manual/Git evidence. No credentials or full customer data are selected.')
    lines.append('SELECT p.product_code,v.id AS product_version_id,v.version_code,v.branch_name,p.repo_id FROM odm_product p JOIN odm_product_version v ON v.product_id=p.id WHERE p.product_code IN ('+pc+','+lit(p['derived_product_code'])+');')
    lines.append('SELECT r.id AS release_id,r.git_tag,r.commit_sha,r.release_status FROM odm_product_release r JOIN odm_product_version v ON v.id=r.product_version_id JOIN odm_product p ON p.id=v.product_id WHERE p.product_code='+pc+';')
    lines.extend(["SELECT id, task_code, task_title, description, work_goal, acceptance_criteria, result_text, started_at FROM odm_project_task ORDER BY id;", "SELECT p.id, p.project_code, p.project_type_id, t.name AS project_type_name FROM odm_project p LEFT JOIN odm_project_type t ON t.id=p.project_type_id ORDER BY p.id;", "SELECT 'DB-CORE-PROJECT-TYPE' AS check_id, CASE WHEN EXISTS(SELECT 1 FROM odm_project p LEFT JOIN odm_project_type t ON t.id=p.project_type_id WHERE p.project_type_id<>0 AND t.id IS NULL) THEN 'FAIL' ELSE 'PASS_DB' END AS result;"])
    lines.append("-- Migration 387: classification configuration; unconfigured historical strings remain valid history.")
    lines.append("SELECT 'DB-REQ-TYPE-STATUS' AS check_id, CASE WHEN EXISTS(SELECT 1 FROM odm_requirement_type WHERE status NOT IN ('enabled','disabled')) THEN 'FAIL' ELSE 'PASS_DB' END AS result;")
    return '\n'.join(lines)+'\n'


def target_readiness_sql(p,dialect):
    # Candidate names explicitly follow SDD. No DDL or invented inserts for future models.
    targets={
        'TARGET-CORE-TASK-FIELDS':('odm_project_task',['description','work_goal','acceptance_criteria','result_text','started_at']),
        'TARGET-CORE-PROJECT-TYPE-ID':('odm_project',['project_type_id']),
        'TARGET-CORE-PROJECT-TYPE':('odm_project_type',['id','name','status','sort_order']),
        'TARGET-REQ':('odm_project_requirement',['id','project_id','product_version_id','owner_id']),
        'TARGET-REQ-TYPE-CONFIG':('odm_requirement_type',['id','name','description','status','sort_order','created_at','updated_at']),
        'TARGET-TASK-SOURCE':('odm_project_task',['source_type','source_id']),
        'TARGET-WORKSPACE-SNAPSHOT':('odm_commit_workspace',['task_id','task_code_snapshot','task_title_snapshot','task_source_type_snapshot','task_source_id_snapshot','task_linked_by','task_linked_at']),
        'TARGET-BOM-BATCH':('odm_bom_update_record',['workspace_id'])}
    out=['-- READ ONLY: candidate field names from SDD / follow-up design, not claimed as implemented.',
         '-- READY_FOR_REVIEW means fields exist, not correctness. Approvals, board and delivery need final design adapters.',
         '-- When final migration uses different names, update this script under that migration task. Never create columns here.']
    for cid,(table,cols) in targets.items():
        out.append('SELECT '+lit(cid)+' AS check_id, CASE WHEN '+schema_pred(dialect,table,cols)+" THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;")
    out.append("SELECT 'TARGET-APPROVAL-DELIVERY-BOARD' AS check_id, 'NEEDS_FINAL_SCHEMA_ADAPTER' AS result;")
    out.append("SELECT 'TARGET-REQ-TYPE-LEGACY-COLUMN' AS check_id, CASE WHEN "+schema_pred(dialect,'odm_project_requirement',['requirement_type'])+" THEN 'READY_FOR_REVIEW' ELSE 'BLOCKED_SCHEMA' END AS result;")
    return '\n'.join(out)+'\n'


def catalog_sql(cases,p):
    out=['-- QA CATALOG ONLY. Run in a separate QA database, NEVER as an application migration.',
         '-- The SQL stores real step/expected-result definitions; it does not execute UI or forge workflow state.',
         'CREATE TABLE IF NOT EXISTS qa_test_case (case_id VARCHAR(40) PRIMARY KEY, case_order INTEGER NOT NULL, tier VARCHAR(24) NOT NULL, scenario VARCHAR(40) NOT NULL, title VARCHAR(255) NOT NULL, actor VARCHAR(80) NOT NULL, dependencies TEXT NOT NULL, prerequisites TEXT NOT NULL, steps TEXT NOT NULL, expected_result TEXT NOT NULL, db_checks TEXT NOT NULL, finding_ids TEXT NOT NULL, baseline_status VARCHAR(30) NOT NULL);',
         'CREATE TABLE IF NOT EXISTS qa_test_run (run_id VARCHAR(80) PRIMARY KEY, app_commit VARCHAR(64) NOT NULL CHECK(LENGTH(app_commit) IN (40,64)), profile_id VARCHAR(80) NOT NULL, database_type VARCHAR(20) NOT NULL, started_at VARCHAR(40) NOT NULL, operator_name VARCHAR(100) NOT NULL);',
         "CREATE TABLE IF NOT EXISTS qa_test_result (run_id VARCHAR(80) NOT NULL,case_id VARCHAR(40) NOT NULL,result VARCHAR(20) NOT NULL CHECK(result IN ('NOT_RUN','PASS','FAIL','BLOCKED','NOT_APPLICABLE')),evidence TEXT NOT NULL,note TEXT NOT NULL,executed_at VARCHAR(40) NOT NULL,PRIMARY KEY(run_id,case_id),CHECK(result<>'PASS' OR LENGTH(TRIM(evidence))>0));",
         '-- Re-import preserves existing definitions/results. Use a fresh QA database when the catalog version changes.']
    keys=['case_id','case_order','tier','scenario','title','actor','dependencies','prerequisites','steps','expected_result','db_checks','finding_ids','baseline_status']
    for i,c in enumerate(cases,1):
        c={**c,'case_order':i}
        replacements={'CGD1-P-LIP':p['product_code'],'CGD1-P-DER':p['derived_product_code'],'CGD1-PRJ-001':p['project_code'],'CGD1-ORD-001':p['order_code'],'CGD1-R1.0':p['release_tag'],'CGD1':p['code_prefix']}
        for k,v in c.items():
            if isinstance(v,str):
                c[k]=re.sub('|'.join(re.escape(x) for x in replacements),lambda m:replacements[m.group()],v)
        out.append('INSERT INTO qa_test_case ('+','.join(keys)+') SELECT '+','.join(lit(c[k]) for k in keys)+' WHERE NOT EXISTS (SELECT 1 FROM qa_test_case WHERE case_id='+lit(c['case_id'])+');')
    out+=['-- List DEMO rows in order; switch tier to DELIVERY for the second pass.',"SELECT case_id,tier,title,actor,dependencies,steps,expected_result,db_checks,baseline_status FROM qa_test_case ORDER BY case_order;",
          '-- Results must be recorded with actual evidence; importing this catalog does not pass any test.']
    return '\n'.join(out)+'\n'


def dependency_closure(cases,roots):
    by_id={c['case_id']:c for c in cases}; found=set(roots)
    while True:
        expanded=found|{d for cid in found for d in re.findall(r'[A-Z]+-\d+',by_id[cid]['dependencies'])}
        if expanded==found:
            return [c['case_id'] for c in cases if c['case_id'] in found]
        found=expanded


def result_template(p):
    run=p['code_prefix']+'-RUN-001'
    return '\n'.join([
        '-- QA DATABASE ONLY. Replace run id, ACTUAL BUILD SHA, date and operator BEFORE execution.',
        '-- The SHA placeholder intentionally fails the length constraint if unchanged.',
        'INSERT INTO qa_test_run(run_id,app_commit,profile_id,database_type,started_at,operator_name) VALUES ('+lit(run)+",'REPLACE_WITH_ACTUAL_BUILD_SHA',"+lit(p['profile_id'])+",'sqlite','REPLACE_WITH_ACTUAL_UTC_TIME','REPLACE_WITH_OPERATOR');",
        'INSERT INTO qa_test_result(run_id,case_id,result,evidence,note,executed_at) SELECT '+lit(run)+",c.case_id,'NOT_RUN','','','' FROM qa_test_case c WHERE EXISTS (SELECT 1 FROM qa_test_run WHERE run_id="+lit(run)+') AND NOT EXISTS (SELECT 1 FROM qa_test_result r WHERE r.run_id='+lit(run)+' AND r.case_id=c.case_id);',
        '-- Do not auto-update to PASS. Record each actual result/evidence after running the application steps.',
        '-- Use a new run_id for a new build; never overwrite a previous acceptance record.'])+'\n'


def result_summary(p,cases):
    run=lit(p['code_prefix']+'-RUN-001')
    lines=['-- QA DATABASE ONLY; READ ONLY. Change run_id if you registered a different one.',
           '-- Missing results and NOT_APPLICABLE for required cases do NOT count as success.']
    scopes={
        'QUICK_WITH_PREREQUISITES':dependency_closure(cases,[c['case_id'] for c in cases if c['tier']=='SMOKE']),
        'DEMO_FULL':dependency_closure(cases,[c['case_id'] for c in cases if c['tier'] in ('SMOKE','DEMO')]+['PERM-01','PERM-02','PERM-03','PERM-04']),
        'CUSTOMER_DELIVERY':dependency_closure(cases,[c['case_id'] for c in cases if c['tier']!='EXTENDED'])}
    for scope,ids in scopes.items():
        passing="COALESCE(r.result,'NOT_RUN')='PASS' AND LENGTH(TRIM(COALESCE(r.evidence,'')))>0"
        lines.append('SELECT '+lit(scope)+' AS scope_name,COUNT(*) AS required_cases, SUM(CASE WHEN '+passing+' THEN 1 ELSE 0 END) AS passed_with_evidence, CASE WHEN EXISTS(SELECT 1 FROM qa_test_run WHERE run_id='+run+') AND COUNT(*)='+str(len(ids))+' AND SUM(CASE WHEN '+passing+' THEN 1 ELSE 0 END)='+str(len(ids))+" THEN 'PASS_REQUIRES_HUMAN_REVIEW' ELSE 'NOT_READY' END AS gate FROM qa_test_case c LEFT JOIN qa_test_result r ON r.case_id=c.case_id AND r.run_id="+run+' WHERE c.case_id IN ('+','.join(lit(x) for x in ids)+');')
    lines.append("SELECT c.case_id,c.tier,c.title,COALESCE(r.result,'NOT_RUN') AS result,r.note FROM qa_test_case c LEFT JOIN qa_test_result r ON r.case_id=c.case_id AND r.run_id="+run+" WHERE COALESCE(r.result,'NOT_RUN')<>'PASS' ORDER BY c.case_order;")
    return '\n'.join(lines)+'\n'


def main():
    ap=argparse.ArgumentParser(description=__doc__)
    ap.add_argument('--profile',type=Path,default=ROOT/'profiles/demo.json')
    ap.add_argument('--out',type=Path,default=ROOT/'sql')
    args=ap.parse_args()
    p=json.loads(args.profile.read_text());validate(p)
    cases=json.loads((ROOT/'profiles/test_cases.json').read_text())
    for dialect in ('sqlite','mysql'):
        dest=args.out/dialect;dest.mkdir(parents=True,exist_ok=True)
        for name,func in [('01_preflight.sql',preflight_sql),('02_seed_master_data.sql',seed_sql),('04_current_db_checks.sql',check_sql),('05_target_schema_readiness.sql',target_readiness_sql)]:
            (dest/name).write_text(func(p,dialect))
    args.out.mkdir(parents=True,exist_ok=True)
    (args.out/'03_test_case_catalog.sql').write_text(catalog_sql(cases,p))
    (args.out/'06_qa_run_registration.sql.example').write_text(result_template(p))
    (args.out/'07_qa_result_summary.sql').write_text(result_summary(p,cases))
    print(json.dumps({'profile':p['profile_id'],'cases':len(cases),'dialects':['sqlite','mysql'],'network_or_database_access':False},ensure_ascii=False))


if __name__=='__main__':
    main()

