// 用独立进程验证真实的命令和日志管道，不依赖图形桌面。
package main

import (
	"os"

	"github.com/ShakePeng/toolbox-plugins/sdk"
)

func main() {
	if err := sdk.Serve(os.Stdin, os.Stdout, func(c sdk.Command) sdk.Reply {
		if len(c.Args) > 0 {
			panic(c.Args[0])
		}
		c.Logger().Info("业务处理完成")
		return sdk.Reply{Visible: true}
	}); err != nil {
		os.Exit(1)
	}
}
