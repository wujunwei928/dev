   * [简介](#简介)
   * [安装](#安装)
      * [go install 安装](#go-install-安装)
      * [下载可执行文件](#下载可执行文件)
      * [使用docker](#使用docker)
   * [更新](#更新)
   * [配置](#配置)
   * [命令列表](#命令列表)
      * [install: 安裝命令到指定PATH](#install-安裝命令到指定path)
      * [search: 搜索服务](#search-搜索服务)
         * [浏览器搜索](#浏览器搜索)
         * [命令行](#命令行)
         * [设置默认配置, 减少命令行书写](#设置默认配置-减少命令行书写)
      * [open: 打开网址或文件夹](#open-打开网址或文件夹)
      * [http: http服务](#http-http服务)
      * [encode: 字符串加密](#encode-字符串加密)
      * [decode: 字符串解密](#decode-字符串解密)
      * [time: 时间转换](#time-时间转换)
      * [json: json工具](#json-json工具)
      * [sql: sql工具](#sql-sql工具)
      * [word: 单词工具](#word-单词工具)
      * [wsl: 回收 WSL 2 虚拟磁盘空间](#wsl-回收-wsl-2-虚拟磁盘空间)
   * [依赖模块](#依赖模块)
   * [常见问题](#常见问题)

# 简介
`dev` 是一个使用golang开发的研发工具, 集成了一系列常用的研发功能, 助力程序员提升研发效率.
使用go开发是可以方便的编译为二进制, 没有脚本语言的包依赖问题.

集成了以下功能:

|功能|说明|
|---|---|
| search | 搜索: 支持打开默认浏览器搜索 和 终端显示搜索结果 |
| open | 打开网址或文件夹 |
| http | http服务: 在运行文件夹启动http服务, 支持下载文件和上传文件, 方便文件传输 |
| install | 安装命令到PATH |
| update | 自更新: 检查并安装新版本, 支持查询最新版本和安装指定版本回滚 |
| encode | 字符串加密: md5, sha1, base64, url, unicode... |
| decode | 字符串解密: base64, url, unicode |
| time | 时间戳转时间, 时间转时间戳 |
| json | json转golang结构体 |
| sql | sql转golang结构体 |
| word | 下划线转驼峰, 驼峰转下划线 |
| wsl | 检查和回收 Windows 上 WSL 2 虚拟磁盘空间 |

**查看帮助**
```bash
dev -h
```
```bash
研发工具箱

Usage:
  dev [command]

Available Commands:
  completion  Generate the autocompletion script for the specified shell
  decode      字符串解密
  encode      字符串加密
  help        Help about any command
  http        http服务
  install     安装命令到PATH
  json        json转换和处理
  open        打开网址或文件路径
  search      搜索
  sql         sql转换和处理
  time        时间格式处理
  word        单词格式转换

Flags:
      --config string   config file (default is $HOME/.dev.yaml)
  -h, --help            help for dev
  -v, --version         version for dev

Use "dev [command] --help" for more information about a command.
```

# 安装
## go install 安装
如果你本机安装有go sdk, 可以直接用go install 安装最新版
```bash
go install github.com/wujunwei928/dev@latest
```

## 下载可执行文件
下载指定系统平台的可执行文件压缩包, 命名格式: `dev_<版本>_<系统>_<架构>.tar.gz` (windows平台为.zip)
下载地址: https://github.com/wujunwei928/dev/releases

解压下载文件, windows没有tar命令, 可用图形解压软件
```bash
tar -zxvf dev_*.tar.gz
```

下载页同时提供 `checksums.txt` (sha256), 建议安装前先校验压缩包
```bash
sha256sum -c checksums.txt
```

> 可以将文件mv到PATH路径, 如果不确定PATH, 可以使用命令的install子命令安装  
> ps: linux避免权限问题, mv 或 install 之前, 先切换到超级用户

可以直接将文件mv到指定的PATH目录, 类似:
```bash
mv dev /usr/local/bin
```

如果不确定PATH目录, 使用工具的`install命令`安装   
install方法详见: [install: 安裝命令到指定PATH](#install-安裝命令到指定path)

## 使用docker
下载镜像  
```bash
docker pull wujunwei928/dev
```

运行docker容器
```bash
docker run -d -p 8899:8899 --name dev_test wujunwei928/dev
```

体验命令
```bash
docker exec -it dev_test /bin/dev -h
```

`127.0.0.1:8899`体验文件http服务  
功能说明详见: [http: http服务](#http-http服务)

> ps: docker渠道不走`dev update`自更新, 升级方式为重新`docker pull`镜像或自行构建  
> 容器内即使更新成功, 结果也会随容器重建而失效

## 更新
`dev update` 会自动识别安装方式, 并选择对应的更新路径

**go install 安装的**: 直接委托go install升级到最新版
```bash
dev update
```

**下载可执行文件安装的**: 从 GitHub Releases 下载当前平台的产物, sha256校验通过并冒烟测试后原子替换
任一步失败旧版原位不动; windows下运行中的dev.exe也可以直接更新
```bash
dev update
```

**只查询最新版本, 不安装**
```bash
dev update --check
```

**安装指定版本, 可用于降级回滚**
```bash
dev update --version v0.2.0
```

**查看当前版本及构建来源**
```bash
dev --version
```

# 配置
工具支持自定义配置, 检索相关命令
默认配置路径: `$HOME/.dev.yaml`

支持配置:
```yaml
http:
# http配置
    port: 8899  # http端口
search:
# 检索配置
    cli_is_desc: true       # 终端显示结果是否倒序
    default_engine: bing    # 默认搜索引擎
    default_type: cli       # 默认检索模式: browser:打开默认浏览器检索; cli: 终端显示搜索结果
sql:
# sql配置
    type: mysql             # 数据库类型
    host: 127.0.0.1:3306    # 数据库host
    username: root          # 数据库用户名
    password: 123456        # 数据库密码
    db: novel               # 数据库名称
    charset: utf8mb4        # 字符类型
update:
# 更新配置
    api_base: https://api.github.com  # GitHub API 端点, 默认 api.github.com, 代理/镜像场景可覆盖
```

flag默认值, flag配置文件配置项, flag用户手动设置项 优先级说明: 
1. 如果配置文件没有设置对应配置项, 使用flag的默认值
2. 如果配置文件有设置配置项, 用户没有设置flag值, 使用配置文件配置项
3. 如果配置文件有设置配置项, 但是用户设置了flag值, 使用用户设置的值, 即使设置的值和默认值相等, 

# 命令列表
## install: 安裝命令到指定PATH
安裝命令到指定PATH, 方便全局使用
```bash
# linux, mac运行
./dev install

# windows运行
.\dev.exe install

# 可上方向键移动, 或输入关键字符检索, 回车选择PATH路径安装
请选择要安装的路径: [可上方向键移动, 或输入关键字符检索] [type to search]:
> C:\Users\94206\go\bin
  C:\Windows\System32\HWAudioDriverLibs
  D:\software\Java\jdk1.8.0_202\bin
  D:\software\Anaconda3
  D:\software\Anaconda3\Library\mingw-w64\bin
  D:\software\Anaconda3\Library\usr\bin
```

## search: 搜索服务
**查看帮助**
```bash
$ dev search -h
```
![image](https://user-images.githubusercontent.com/3396697/185736335-cf6956d9-42e7-4c0c-bcd3-e0a26a67359b.png)


**使用方式**
```bash
# 长标签模式
dev search --type=搜索类型[打开默认浏览器/终端显示] --mode=搜索引擎[bing/baidu/google/...] --desc=true  "搜索query"

# 短标签模式
dev search -t 搜索类型[打开默认浏览器/终端显示] -m 搜索引擎[bing/baidu/google/...] --desc=true "搜索query"
```

### 浏览器搜索
**指定搜索引擎, 检索query**
```bash
dev search -m bing -t browser "golang slice"
```

### 命令行
在终端里直接显示检索结果, 适用于习惯命令行或服务器没有浏览器的模式下使用, 因为结果显示信息较多, 为了方便查看, `搜索结果默认倒序显示`
> 1. 命令行模式必须指定query
> 2. windows下尽量使用windows terminal, 支持鼠标点击链接跳转

**默认倒序显示**
```bash
dev search -t cli -m bing "golang slice"
```

**强制正序显示**
```bash
dev search -t cli -m bing "golang slice" --desc=false
```

**site检索: 搜索引擎的site检索, 指定检索某个网站的索引内容**
```bash
dev search "golang site:cnblogs.com"
```


### 设置默认配置, 减少命令行书写
```yaml
search:
    cli_is_desc: true       # 终端显示结果是否倒序
    default_engine: bing    # 默认搜索引擎
    default_type: cli       # 默认检索模式: browser:打开默认浏览器检索; cli: 终端显示搜索结果
```
可以将自己常用的搜索习惯设置到配置, 平常检索只需 `dev search 检索关键词`

## open: 打开网址或文件夹
**打开文件夹**
```bash
dev open .
```

**使用默认浏览器打开网址**
```bash
dev open https://www.baidu.com/
```
> ps: 网址必须带协议

## http: http服务
快速启动http服务, 方便文件传输, 支持文件上传下载
默认端口: 8899, 支持命令行或配置自定义

**启动http服务**
```bash
dev http
```

**指定端口启动**
```bash
dev http -p 8080
```

**启用上传文件功能** (默认关闭, 同名文件默认拒绝覆盖)
```bash
dev http --use_upload
```

**上传时允许覆盖同名文件**
```bash
dev http --use_upload --overwrite
```

**仅本机访问** (默认监听局域网, 方便跨设备传输文件)
```bash
dev http --lan=false
```

**主界面**

![image](https://user-images.githubusercontent.com/3396697/185265872-2bf24b42-1281-442e-8cf6-5eb90e4f93ac.png)


**下载界面**

![image](https://user-images.githubusercontent.com/3396697/185266236-d714b180-47ae-40ba-a62e-6bd6bbaba3b9.png)


## encode: 字符串加密
字符串加密: 支持 md5, sha1, base64, url加密, unicode...

**使用方式**
```bash
# md5加密
dev encode md5 golang

# sha1加密
dev encode sha1 golang

# base64加密
dev encode base64 golang

# url加密
dev encode url "name=张三&age=18"

# sha1加密
dev encode unicode 中国人
```

## decode: 字符串解密
字符串解密, 支持: base64, url, unicode...

**打开文件夹**
```bash
# base64
dev decode base64 5Lit5Zu95Lq6

# url
dev decode url name%3D%E5%BC%A0%E4%B8%89%26age%3D18

# unicode
dev decode unicode "\u4e2d\u56fd\u4eba"
```

## time: 时间转换
**解析时间戳**
```bash
# 解析当前时间戳
dev time parse

# 解析指定时间戳
dev time parse 123
```

**计算时间**
```bash
# 获取某个时间的时间戳
dev time calc -c "2022-08-17 19:40:11" -d 0

# 指定时间增加10分钟 (支持 "ns", "us" (or "µ s"), "ms", "s", "m", "h")
dev time calc -c "2022-08-17 19:40:11" -d +10m

# 指定时间减少10分钟
dev time calc -c "2022-08-17 19:40:11" -d -10m
```

## json: json工具
**json转golang结构体**
```bash
dev json struct '{"name":"zhangsan","list":["a", "b", "c"]}'
```

## sql: sql工具
**转golang结构体**
**查看帮助**
```bash
dev sql struct -h
```
```bash
sql转换

Usage:
  dev sql struct [flags]

Flags:
      --charset string    请输入数据库的编码 (default "utf8mb4")
      --db string         请输入数据库名称
  -h, --help              help for struct
      --host string       请输入数据库的HOST (default "127.0.0.1:3306")
      --password string   请输入数据库的密码
      --table string      请输入表名称
      --type string       请输入数据库实例类型 (default "mysql")
      --username string   请输入数据库的账号

Global Flags:
      --config string   config file (default is $HOME/.dev.yaml)
```

**指定数据表生成结构体**
```bash
# dev sql struct --type=数据库类型 --host=数据库host --username=用户名 --password=密码 --db=数据库名 --table=表名
dev sql struct --type=mysql --host="127.0.0.1:3306" --username=root --password=123456 --db=blog --table=user
```

## word: 单词工具
**查看帮助**
```bash
dev word -h
```

**使用方式**
```bash
# 转大写
dev word -m 1 abc

# 转小写
dev word -m 2 ABC

# 下划线转驼峰
dev word -m 3 abc_def

# 下划线转驼峰(首个单词首字母小写)
dev word -m 4 abc_def

# 驼峰转下划线
dev word -m 5 AbcDefGhk
```


## wsl: 回收 WSL 2 虚拟磁盘空间

从 Windows 宿主机运行，可在 cmd.exe 或 pwsh 中使用。命令直接调用 Windows 和 WSL，无需安装 PowerShell 7。

```text
dev wsl
dev wsl list
dev wsl plan --distro "<发行版完整名称>"
dev wsl compact --distro "<发行版完整名称>"
```

- 直接运行 `dev wsl` 打开操作菜单。交互终端中，`plan` 或 `compact` 省略 `--distro` 时可以从列表选择一个发行版。
- `list` 和 `plan` 只读。发行版、注册的 VHDX 路径、宿主卷及可用空间均从当前 Windows 用户的环境取得。
- `compact` 会停止目标发行版并压缩虚拟磁盘，随后验证发行版能启动并读取根文件系统。请先保存目标发行版里的工作。
- `list`、`plan`、`compact` 都支持 `--json`。JSON 模式不交互，`plan` 和 `compact` 需要 `--distro`，`compact` 还需要 `--yes`。`--yes` 只跳过工具自身的确认，Windows UAC 仍可能要求授权。

本机 WSL 支持原生压缩时优先使用原生命令。旧版 WSL 使用 `fstrim` 和管理员 DiskPart，只停止选中的发行版。旧版 DiskPart 需要能验证为同一文件的兼容 DOS 路径，遇到旧版工具无法处理的长路径或非 ASCII 路径时请升级到支持原生压缩的 WSL。Docker Desktop 管理的发行版和 VHDX 由 Docker 工具处理。

# 依赖模块
|模块|作用|
|---|---|
| [github.com/spf13/cobra](https://github.com/spf13/cobra) | 命令行交互 |
| [github.com/spf13/viper](https://github.com/spf13/viper) | 配置管理 |
| [github.com/go-resty/resty/v2](https://github.com/go-resty/resty/v2) | HTTP 和 REST 客户端 |
| [github.com/tidwall/gjson](https://github.com/tidwall/gjson) | 使用一行代码获取JSON的值 |
| [github.com/PuerkitoBio/goquery](https://github.com/PuerkitoBio/goquery)  | jQuery语法解析html页面 |
| [github.com/mitchellh/go-homedir](https://github.com/mitchellh/go-homedir)  | 用于检测用户的主目录 |
| [github.com/pterm/pterm](https://github.com/pterm/pterm)  | 终端样式组件 |


# 常见问题
1. 如果相关参数值值有空格或特殊符号(如:&), 需要用双引号 "s=golang slice&b=2"

