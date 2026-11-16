// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package cmd

import (
	"context"
	"fmt"

	"gitea.dev/modules/git"
	"gitea.dev/services/odm"

	"github.com/urfave/cli/v3"
)

func newOrgCommand() *cli.Command {
	return &cli.Command{
		Name:  "org",
		Usage: "Modify organizations",
		Commands: []*cli.Command{
			microcmdOrgRenameSystem(),
		},
	}
}

func microcmdOrgRenameSystem() *cli.Command {
	return &cli.Command{
		Name:   "rename-system",
		Usage:  "Rename the system organization (login name and display name) using the official rename path",
		Action: runRenameSystemOrg,
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:     "name",
				Usage:    "New organization login name (URL / code)",
				Required: true,
			},
			&cli.StringFlag{
				Name:  "full-name",
				Usage: "New organization display name",
			},
		},
	}
}

func runRenameSystemOrg(ctx context.Context, c *cli.Command) error {
	if err := initDB(ctx); err != nil {
		return err
	}
	if err := git.InitSimple(); err != nil {
		return err
	}

	org, err := odm.RenameSystemOrg(ctx, c.String("name"), c.String("full-name"))
	if err != nil {
		return err
	}
	fmt.Printf("System organization updated: id=%d name=%s full_name=%s\n", org.ID, org.Name, org.FullName)
	return nil
}
