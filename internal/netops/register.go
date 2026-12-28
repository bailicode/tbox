package netops

import "github.com/bailicode/saber/internal/cli"

func init() {
	cli.Register(cli.GroupNet, NewPortCmd)
	cli.Register(cli.GroupNet, NewIPCmd)
	cli.Register(cli.GroupNet, NewProbeCmd)
	cli.Register(cli.GroupNet, NewProxyCmd)
	cli.Register(cli.GroupNet, NewFSCmd)
}
