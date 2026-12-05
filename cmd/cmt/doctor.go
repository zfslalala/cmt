package cmt

import (
	"fmt"

	"github.com/spf13/cobra"
	"github.com/zfslalala/cmt/internal/doctor"
)

func newDoctorCommand() *cobra.Command {
	opts := doctor.Options{}
	cmd := &cobra.Command{
		Use:           "doctor",
		Short:         "检查运行环境（git / 配置 / 模型 / 知识库 / 工作树）",
		Long:          "逐项检查 qg 的运行环境：git 版本、当前仓库、qg.hjson 配置与是否可能泄露密钥、模型连通性、知识库挂载状态、残留工作树。只读，不修改任何状态。",
		SilenceErrors: true,
		SilenceUsage:  true,
		Args:          cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			items := doctor.Run(opts)
			ok, warn, fail := 0, 0, 0
			for _, it := range items {
				mark := "✓"
				switch it.Level {
				case doctor.LevelWarn:
					mark = "⚠"
					warn++
				case doctor.LevelFail:
					mark = "✗"
					fail++
				default:
					ok++
				}
				fmt.Printf("%s %s：%s\n", mark, it.Name, it.Detail)
				if it.Hint != "" {
					fmt.Printf("    → %s\n", it.Hint)
				}
			}
			fmt.Printf("\n%d 项通过，%d 项警告，%d 项失败\n", ok, warn, fail)
			if doctor.HasFailure(items) {
				return fmt.Errorf("存在需要处理的检查项")
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&opts.SkipNetwork, "no-network", false, "跳过模型连通性检查（离线或不想发请求时使用）")
	cmd.Flags().StringVar(&opts.Dir, "dir", "", "检查指定目录（默认当前目录）")
	return cmd
}
