-- ColaFlow T29: MySQL / MariaDB 手工导入、更新物料库存。
-- 先升级并启动 ColaFlow 使迁移 462 创建库存表，再在同一 SQL 会话执行下面的分段。
-- 本脚本不读取 E10，不会创建后台作业。不提供真实的物料、仓库或数量值。

-- 1. 建本会话暂存表。按「物料编码 + 仓 + 库位 + 批次 + 存储单位」准备一条余额。
CREATE TEMPORARY TABLE IF NOT EXISTS tmp_colaflow_material_stock (
    material_code  VARCHAR(100) NOT NULL,
    warehouse_code VARCHAR(64)  NOT NULL,
    warehouse_name VARCHAR(255) NOT NULL DEFAULT '',
    location_code  VARCHAR(64)  NOT NULL DEFAULT '',
    location_name  VARCHAR(255) NOT NULL DEFAULT '',
    lot_no         VARCHAR(80)  NOT NULL DEFAULT '',
    storage_unit   VARCHAR(30)  NOT NULL,
    quantity       DECIMAL(24,6) NOT NULL,
    PRIMARY KEY (material_code, warehouse_code, location_code, lot_no, storage_unit)
) ENGINE = InnoDB;

-- 2. 通过自己准备的 INSERT 或 INSERT ... SELECT 装载实际暂存数据。
-- 空库位或无批次请留空字符串。数量为该行的完整现存量，不是增量。
-- 同一单位请使用同一字典编码；不同单位不会自动折算。
-- 示例占位符（不要原样执行）：
-- INSERT INTO tmp_colaflow_material_stock
--     (material_code, warehouse_code, warehouse_name, location_code, location_name, lot_no, storage_unit, quantity)
-- VALUES ('实际物料编码', '仓库编码', '仓库名称', '库位编码', '库位名称', '实际批次', '单位编码', 0);

-- 3. 预览校验。返回任何记录时，应修正后再导入：
SELECT s.material_code, s.warehouse_code, s.location_code, s.lot_no, s.storage_unit
FROM tmp_colaflow_material_stock AS s
LEFT JOIN odm_material AS m ON BINARY m.material_code = BINARY s.material_code
WHERE m.id IS NULL
   OR TRIM(s.warehouse_code) = ''
   OR TRIM(s.storage_unit) = ''
   OR s.warehouse_code <> TRIM(s.warehouse_code)
   OR s.storage_unit <> TRIM(s.storage_unit);

-- 4. 手工执行整批新增或覆盖。空批、未知物料、空仓或空单位不会写入任何库存。
-- 同键覆盖为本次余额，没出现在本批的其他库存行不变。
START TRANSACTION;
SET @material_stock_import_ok := (
    EXISTS (SELECT 1 FROM tmp_colaflow_material_stock)
    AND NOT EXISTS (
        SELECT 1
        FROM tmp_colaflow_material_stock AS s
        LEFT JOIN odm_material AS m ON BINARY m.material_code = BINARY s.material_code
        WHERE m.id IS NULL
           OR TRIM(s.warehouse_code) = ''
           OR TRIM(s.storage_unit) = ''
           OR BINARY s.warehouse_code <> BINARY TRIM(s.warehouse_code)
           OR BINARY s.storage_unit <> BINARY TRIM(s.storage_unit)
    )
);

INSERT INTO odm_material_stock
    (material_id, warehouse_code, warehouse_name, location_code, location_name, lot_no, storage_unit, quantity, updated_at)
SELECT m.id, s.warehouse_code, s.warehouse_name, s.location_code, s.location_name,
       s.lot_no, s.storage_unit, s.quantity, UTC_TIMESTAMP()
FROM tmp_colaflow_material_stock AS s
JOIN odm_material AS m ON BINARY m.material_code = BINARY s.material_code
WHERE @material_stock_import_ok = 1
ON DUPLICATE KEY UPDATE
    warehouse_name = VALUES(warehouse_name),
    location_name  = VALUES(location_name),
    quantity       = VALUES(quantity),
    updated_at     = VALUES(updated_at);

SELECT IF(@material_stock_import_ok = 1, '已执行写入', '未写入：空批或存在不合规数据') AS import_status;
-- 若 INSERT 报错，执行 ROLLBACK，不要继续执行 COMMIT。
COMMIT;

-- 5. 单条调整可用同一条导入路径（暂存表只放一行）。
-- 库存清零：该键仍列入暂存，quantity = 0。页面会区分零余额与无记录。
-- 移库或更正批次 / 单位：写入新键前，旧键也应导入零余额或在核对后手工删除。
-- 不会因某行没出现在本批数据中而自动清零或删除。
-- 刷新前请使用清空后的暂存表，或新开会话：
-- DROP TEMPORARY TABLE tmp_colaflow_material_stock;
