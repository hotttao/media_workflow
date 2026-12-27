package workflow

import (
	"github.com/spf13/cobra"
	rootcmd "media_agent/media_cli/cmd"
)

// Cmd workflow 一级命令（caller 编排：组装 bundle + SubmitJob + job 查询）。
var Cmd = &cobra.Command{
	Use:   "workflow",
	Short: "workflow caller: assemble JobInput bundle + SubmitJob + job ops",
}

func init() {
	Cmd.AddCommand(submitJobCmd)
	rootcmd.RegisterCmd(Cmd)
}
