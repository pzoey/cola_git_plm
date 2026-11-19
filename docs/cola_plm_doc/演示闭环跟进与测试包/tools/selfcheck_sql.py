#!/usr/bin/env python3
"""Validate fixture SQL logic in disposable SQLite schema samples.

NOT application tests, NOT a schema migration, NEVER pass a business DB path.
Schema samples contain the observed columns/constraints needed for these SQL
tests, not a full Gitea installation. MySQL is not executed here.
"""
import copy
import json
import sqlite3
import tempfile
from pathlib import Path
import build_sql as b

P=json.loads((b.ROOT/'profiles/demo.json').read_text())
CASES=json.loads((b.ROOT/'profiles/test_cases.json').read_text())
reports=[]


def schema(path,active_admin=True):
    conn=sqlite3.connect(path)
    for table,columns in b.table_specs(P).items():
        defs=[]
        for col in columns:
            if col=='id':
                defs.append('`id` INTEGER PRIMARY KEY AUTOINCREMENT')
            else:
                numeric=col.endswith('_id') or col in ('required','visible','editable','sort_order','is_active','is_admin','prohibit_login','type','shelf_life_days','purchase_price','min_purchase_qty')
                defs.append('`'+col+'` '+('NUMERIC' if numeric else 'TEXT')+' NOT NULL')
        for name in ('code','supplier_code','customer_code','attribute_code','material_code','lower_name'):
            if name in columns: defs.append('UNIQUE(`'+name+'`)')
        if table=='odm_category_attribute': defs.append('UNIQUE(category_id,attribute_id)')
        conn.execute('CREATE TABLE `'+table+'` ('+','.join(defs)+')')
    conn.execute('INSERT INTO `user` (lower_name,is_active,is_admin,prohibit_login,type) VALUES (?,1,1,?,0)',(P['admin_username'],0 if active_admin else 1))
    # Additional minimal observed tables for read-only current DB assertions.
    for ddl in [
        'CREATE TABLE repository(id INTEGER PRIMARY KEY)',
        'CREATE TABLE odm_product(id INTEGER PRIMARY KEY,product_code TEXT,repo_id INTEGER,source_product_id INTEGER,source_release_id INTEGER,source_commit_sha TEXT,source_git_tag TEXT)',
        'CREATE TABLE odm_product_version(id INTEGER PRIMARY KEY,product_id INTEGER,version_code TEXT,branch_id INTEGER,branch_name TEXT,active_release_id INTEGER,source_release_id INTEGER)',
        'CREATE TABLE branch(id INTEGER PRIMARY KEY,repo_id INTEGER,name TEXT,is_deleted INTEGER)',
        'CREATE TABLE odm_commit_workspace(id INTEGER PRIMARY KEY,product_id INTEGER,product_version_id INTEGER,status TEXT,commit_sha TEXT)',
        'CREATE TABLE odm_bom_update_record(id INTEGER PRIMARY KEY,product_version_id INTEGER,update_status TEXT,commit_sha TEXT)',
        'CREATE TABLE odm_bom(id INTEGER PRIMARY KEY,product_version_id INTEGER,material_id INTEGER,quantity NUMERIC)',
        'CREATE TABLE odm_product_release(id INTEGER PRIMARY KEY,repo_id INTEGER,product_version_id INTEGER,git_tag TEXT,commit_sha TEXT,bom_snapshot TEXT,release_status TEXT)',
        'CREATE TABLE odm_project(id INTEGER PRIMARY KEY,project_code TEXT)',
        'CREATE TABLE odm_project_order(id INTEGER PRIMARY KEY,project_id INTEGER,order_code TEXT,quantity INTEGER,amount_fen INTEGER)',
        'CREATE TABLE odm_project_order_delivery(id INTEGER PRIMARY KEY,order_id INTEGER,quantity INTEGER)',
        'CREATE TABLE odm_project_order_payment(id INTEGER PRIMARY KEY,order_id INTEGER,amount_fen INTEGER)']:
        conn.execute(ddl)
    conn.commit();conn.close()


def execute(path,sql):
    conn=sqlite3.connect(path)
    try:
        conn.executescript(sql)
        conn.commit()
    except Exception:
        conn.rollback()
        raise
    finally:
        conn.close()


def counts(path):
    with sqlite3.connect(path) as conn:
        return {t:conn.execute('SELECT COUNT(*) FROM `'+t+'`').fetchone()[0] for t in list(b.table_specs(P)) if t!='user'}


def selects(path,sql):
    # Generated check SQL contains no semicolons inside literals.
    clean='\n'.join(line for line in sql.splitlines() if not line.lstrip().startswith('--'))
    with sqlite3.connect('file:'+str(path)+'?mode=ro',uri=True) as conn:
        conn.execute('PRAGMA query_only=ON')
        return [row for stmt in clean.split(';') if stmt.strip() for row in conn.execute(stmt)]


with tempfile.TemporaryDirectory(prefix='colagitplm-sql-selfcheck-') as folder:
    path=Path(folder)/'sample.sqlite';schema(path)
    sql=b.seed_sql(P,'sqlite');execute(path,sql)
    first=counts(path)
    assert first=={'odm_category':3,'odm_supplier':2,'odm_customer':2,'odm_attribute':3,'odm_material':6,'odm_category_attribute':3},first
    reports.append('PASS: six master-data tables, exact expected counts')
    execute(path,sql);assert counts(path)==first
    reports.append('PASS: repeat seed is idempotent')
    with sqlite3.connect(path) as conn:
        conn.execute("DELETE FROM odm_customer WHERE customer_code='CGD1-CUST-002'")
        conn.execute("UPDATE odm_material SET material_name='existing different value' WHERE material_code='CGD1-M-TUBE'")
    before=counts(path)
    try:
        execute(path,sql)
        raise AssertionError('Conflict was not rejected')
    except sqlite3.IntegrityError:
        pass
    assert counts(path)==before
    with sqlite3.connect(path) as conn:
        assert conn.execute("SELECT material_name FROM odm_material WHERE material_code='CGD1-M-TUBE'").fetchone()[0]=='existing different value'
    reports.append('PASS: late collision rolls back earlier inserts, no overwrite')
    noadmin=Path(folder)/'no-admin.sqlite';schema(noadmin,False)
    try:
        execute(noadmin,sql)
        raise AssertionError('Disabled admin accepted')
    except sqlite3.IntegrityError:
        pass
    assert all(v==0 for v in counts(noadmin).values())
    reports.append('PASS: missing/disabled administrator blocks all business inserts')
    missing=Path(folder)/'missing-schema.sqlite';schema(missing)
    with sqlite3.connect(missing) as conn:
        conn.execute('ALTER TABLE odm_customer RENAME COLUMN remark TO unexpected_column')
    try:
        execute(missing,sql)
        raise AssertionError('Missing column accepted')
    except sqlite3.IntegrityError:
        pass
    assert all(v==0 for v in counts(missing).values())
    reports.append('PASS: observed schema mismatch blocks seed')
    ready=selects(path,b.target_readiness_sql(P,'sqlite'))
    assert all(row[1]=='BLOCKED_SCHEMA' for row in ready[:-1]),ready
    reports.append('PASS: unimplemented target schema is BLOCKED, not PASS')
    checks=selects(path,b.check_sql(P,'sqlite'))
    assert all(row[1]=='BLOCKED_DATA' for row in checks if row[0].startswith(('DB-PROD','DB-COMMIT','DB-BOM','DB-REL','DB-ORDER'))),checks
    reports.append('PASS: absent workflow subjects never produce vacuous PASS_DB')
    positive=Path(folder)/'positive-invariants.sqlite';schema(positive);execute(positive,sql)
    sha='a'*40
    with sqlite3.connect(positive) as conn:
        conn.executemany('INSERT INTO repository VALUES (?)',[(1,),(2,)])
        conn.execute('INSERT INTO odm_product VALUES (1,?,1,0,0,?,?)',(P['product_code'],'',''))
        conn.execute('INSERT INTO odm_product VALUES (2,?,2,1,1,?,?)',(P['derived_product_code'],sha,P['release_tag']))
        conn.execute("INSERT INTO branch VALUES (1,1,'V1',0)")
        conn.execute("INSERT INTO odm_product_version VALUES (1,1,'V1',1,'V1',0,0)")
        conn.execute("INSERT INTO odm_product_version VALUES (2,1,'V2',2,'V2',0,1)")
        conn.execute("INSERT INTO odm_commit_workspace VALUES (1,1,1,'completed',?)",(sha,))
        conn.execute("INSERT INTO odm_bom_update_record VALUES (1,1,'committed',?)",(sha,))
        for material,quantity in [('BULK',3.7),('TUBE',1),('LABEL',1)]:
            conn.execute('INSERT INTO odm_bom(product_version_id,material_id,quantity) SELECT 1,id,? FROM odm_material WHERE material_code=?',(quantity,P['code_prefix']+'-M-'+material))
        conn.execute("INSERT INTO odm_product_release VALUES (1,1,1,?,?,?,'released')",(P['release_tag'],sha,'[{"fixture":true}]'))
        conn.execute('INSERT INTO odm_project VALUES (1,?)',(P['project_code'],))
        conn.execute('INSERT INTO odm_project_order VALUES (1,1,?,5000,1000000)',(P['order_code'],))
        conn.executemany('INSERT INTO odm_project_order_delivery VALUES (?,1,?)',[(1,3000),(2,2000)])
        conn.executemany('INSERT INTO odm_project_order_payment VALUES (?,1,?)',[(1,600000),(2,400000)])
    observed={r[0]:r[1] for r in selects(positive,b.check_sql(P,'sqlite')) if str(r[0]).startswith('DB-')}
    assert observed and all(v=='PASS_DB' for v in observed.values()),observed
    with sqlite3.connect(positive) as conn:
        conn.execute('UPDATE odm_bom SET quantity=9 WHERE material_id=(SELECT id FROM odm_material WHERE material_code=?)',(P['code_prefix']+'-M-BULK',))
        conn.execute("UPDATE odm_product SET source_commit_sha='wrong' WHERE id=2")
        conn.execute('UPDATE odm_project_order_payment SET amount_fen=1 WHERE id=2')
    broken={r[0]:r[1] for r in selects(positive,b.check_sql(P,'sqlite')) if str(r[0]).startswith('DB-')}
    assert all(broken[k]=='FAIL' for k in ('DB-BOM-FINAL','DB-DERIVE-01','DB-ORDER-01')),broken
    reports.append('PASS: read-only invariants accept matching local samples and reject wrong BOM/source SHA/payment totals')
    qa=Path(folder)/'qa.sqlite';catalog=b.catalog_sql(CASES,P)
    execute(qa,catalog);execute(qa,catalog)
    with sqlite3.connect(qa) as conn:
        assert conn.execute('SELECT COUNT(*) FROM qa_test_case').fetchone()[0]==60
        assert conn.execute('SELECT COUNT(*) FROM qa_test_result').fetchone()[0]==0
        try:
            conn.execute("INSERT INTO qa_test_result VALUES ('run','A-01','PASS','','','')")
            raise AssertionError('PASS without evidence accepted')
        except sqlite3.IntegrityError:
            pass
    reports.append('PASS: 60 SQL case definitions, repeat import safe, empty evidence cannot PASS')
    summaries=selects(qa,b.result_summary(P,CASES))
    gates=[r for r in summaries if r[0] in ('QUICK_WITH_PREREQUISITES','DEMO_FULL','CUSTOMER_DELIVERY')]
    assert [(r[1],r[2],r[3]) for r in gates]==[(25,0,'NOT_READY'),(39,0,'NOT_READY'),(55,0,'NOT_READY')],gates
    try:
        execute(qa,b.result_template(P))
        raise AssertionError('Unfilled actual commit placeholder accepted')
    except sqlite3.IntegrityError:
        pass
    reports.append('PASS: absent results keep 25/39/55 gates NOT_READY; unfilled actual build SHA is rejected')
    seen=set()
    for case in CASES:
        assert set(b.re.findall(r'[A-Z]+-\d+',case['dependencies']))<=seen,case
        seen.add(case['case_id'])
    reports.append('PASS: dependency order is acyclic and complete')
    alt=copy.deepcopy(P);alt.update(code_prefix='CGD10',attribute_prefix='cgd10_',profile_id='alternate')
    for key in ('product_code','derived_product_code','project_code','order_code','release_tag'):
        alt[key]=alt[key].replace('CGD1','CGD10')
    b.validate(alt);other=b.catalog_sql(CASES,alt)
    assert 'CGD100' not in other and 'CGD10-P-LIP' in other
    assert 'CGD10-CUST-001' in b.seed_sql(alt,'sqlite')
    reports.append('PASS: namespace substitution is single-pass and does not corrupt prefixes')

print(json.dumps({'scope':'Disposable SQLite SQL-logic tests only; not application acceptance','checks':reports,'mysql_runtime_tested':False,'remote_database_access':False},ensure_ascii=False,indent=2))
