package fileops

import "github.com/bailicode/saber/internal/cli"

func init() {
	cli.Register(cli.GroupFile, NewCpCmd)
	cli.Register(cli.GroupFile, NewHashCmd)
	cli.Register(cli.GroupFile, NewPassCmd)
}
