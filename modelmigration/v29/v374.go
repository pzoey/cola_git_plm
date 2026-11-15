package v29

import (
	"context"
	"fmt"

	"gitea.dev/modelmigration/base"
)

func BackfillODMProductTeams(
	_ context.Context,
	x base.EngineMigration,
) error {
	// 为历史产品分支创建团队。
	// 使用 ProductVersion.CreatedBy 作为初始负责人。
	_, err := x.Exec(`
		INSERT INTO product_team
			(product_version_id, team_leader_id, created_at, updated_at)
		SELECT
			v.id,
			v.created_by,
			CURRENT_TIMESTAMP,
			CURRENT_TIMESTAMP
		FROM odm_product_version v
		LEFT JOIN product_team t
			ON t.product_version_id = v.id
		WHERE t.id IS NULL
			AND v.created_by > 0
	`)
	if err != nil {
		return fmt.Errorf("初始化历史产品团队失败: %w", err)
	}

	// 为历史团队添加负责人记录。
	_, err = x.Exec(`
		INSERT INTO product_team_member
			(product_team_id, user_id, team_role, joined_at, created_at)
		SELECT
			t.id,
			t.team_leader_id,
			'leader',
			CURRENT_TIMESTAMP,
			CURRENT_TIMESTAMP
		FROM product_team t
		LEFT JOIN product_team_member m
			ON m.product_team_id = t.id
			AND m.user_id = t.team_leader_id
		WHERE m.id IS NULL
			AND t.team_leader_id > 0
	`)
	if err != nil {
		return fmt.Errorf("初始化历史产品团队负责人失败: %w", err)
	}

	return nil
}
