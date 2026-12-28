package devops

import (
	_ "time/tzdata"

	"github.com/bailicode/saber/internal/cli"
)

func init() {
	cli.Register(cli.GroupDev, NewTsCmd)
	cli.Register(cli.GroupDev, NewCodecCmd)
	cli.Register(cli.GroupDev, NewJSONCmd)
}
