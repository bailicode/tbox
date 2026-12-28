package sysops

import "github.com/bailicode/saber/internal/cli"

func init() {
	cli.Register(cli.GroupSys, NewSysCmd)
	cli.Register(cli.GroupSys, NewPsCmd)
	cli.Register(cli.GroupSys, NewDuCmd)
	cli.Register(cli.GroupSys, NewTailCmd)
	cli.Register(cli.GroupSys, NewWatchCmd)
}
