package cmd

import (
	"log"
	"os"
	"path"
	"path/filepath"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/wujunwei928/dev/internal/updater"
)

var (
	Version string // 版本号, release 构建经 -ldflags "-X github.com/wujunwei928/dev/cmd.Version=X.Y.Z" 注入, 平时留空

	cfgFile string // 自定义配置路径, 类似 ~/.bashrc
)

// rootCmd represents the base command when called without any subcommands
var rootCmd = &cobra.Command{
	Use:              "dev",
	Short:            "研发工具箱",
	PersistentPreRun: func(*cobra.Command, []string) { initConfig() },
	Long:             `研发工具箱`,
	Version:          updater.CurrentVersion(Version).Version, // 三级解析: ldflags 注入 > buildinfo 主模块版本 > devel+短commit, 会有 -v 和 --version 选项
	// Uncomment the following line if your bare application
	// has an action associated with it:
	// Run: func(cmd *cobra.Command, args []string) { },
}

// Execute adds all child commands to the root command and sets flags appropriately.
// This is called by main.main(). It only needs to happen once to the rootCmd.
func Execute() {
	err := rootCmd.Execute()
	if err != nil {
		os.Exit(1)
	}
}

func init() {
	// 指定自定义配置文件
	rootCmd.PersistentFlags().StringVar(&cfgFile, "config", "", "config file (default is $HOME/.dev.yaml)")

	// 添加子命令
	rootCmd.AddCommand(NewCmdConsole()) // 类似ipython的交互式命令行
	rootCmd.AddCommand(NewCmdInstall()) // 安装命令到PATH
	rootCmd.AddCommand(NewCmdSearch())  // 搜索
	rootCmd.AddCommand(NewCmdOpen())    // 打开文件或目录
	rootCmd.AddCommand(NewCmdHttp())    // http服务
	rootCmd.AddCommand(NewCmdUrl())     // 打开网址，文件夹或文件
	rootCmd.AddCommand(NewCmdGo())      // go相关
	rootCmd.AddCommand(NewCmdWSL())
	rootCmd.AddCommand(NewCmdUpdate()) // 更新检查与升级
}

func initConfig() {
	// Use config file from the flag.
	if len(cfgFile) > 0 {
		// Use config file from the flag.
		viper.SetConfigFile(cfgFile)
		if err := viper.ReadInConfig(); err != nil {
			log.Fatalf("viper read config fail: %s", err.Error())
		}
	}

	// use config from home directory!
	// Find home directory.
	home, err := os.UserHomeDir()
	if err != nil {
		log.Fatalf("get home dir fail: %s", err.Error())
	}

	// Search config in home directory with name ".dev.yaml"
	defaultCfgFile, err := filepath.Abs(path.Join(home, ".dev.yaml"))
	if err != nil {
		log.Fatalf("get default config path fail: %s", err.Error())
	}
	viper.SetConfigFile(defaultCfgFile)
	if _, err := os.Stat(defaultCfgFile); err != nil {
		if !os.IsNotExist(err) {
			log.Fatalf("check default config file is exists fail: %s", err.Error())
		}

		// 用户未指定config路径时, 如果默认配置文件不存在, 自动创建
		ViperInitSet()
		err := viper.SafeWriteConfigAs(defaultCfgFile)
		if err != nil {
			log.Fatalf("default config not exist, auto create fail: %s", err.Error())
		}
	}

	if err := viper.ReadInConfig(); err != nil {
		log.Fatalf("viper read config fail: %s", err.Error())
	}
}

// ViperInitSet viper 初始化设置
func ViperInitSet() {
	// http
	viper.Set(HttpConfigPort, DefaultHttpPort)

	// search
	viper.Set(SearchConfigEngine, DefaultSearchEngine)
	viper.Set(SearchConfigType, DefaultSearchType)
	viper.Set(SearchConfigCliIsDesc, DefaultCliIsDesc)
}
