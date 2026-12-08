# 🐸 RAINY_FROG ☔

**让一场轻柔的小雨落在你的桌面上，还有一只会在雨里蹦跶的小绿蛙。**

参考 [yike-shi/WINTER_IS_COMING](https://github.com/yike-shi/WINTER_IS_COMING)（桌面下雪）的架构做的雨蛙版：
一个透明、鼠标穿透的全屏分层窗口盖在最上层，里面下着带三层视差的小雨；
青蛙蹲在屏幕底部，**点它就跳**，不点它它也会隔一会儿自己蹦一下。

> Made with 💙 by 小灵儿 for 哥哥 · 素材由 AI 生成

## ✨ 效果

- ☔ **轻雨**：三层深度视差（远小慢淡 / 近大快亮），斜落的雨丝 + 底部淡淡的积水反光
- 🐸 **小绿蛙**：动漫风格的贴图精灵，待机 / 跳跃两帧，跳跃带挤压（squash & stretch）动画
- 👆 **点击它会跳**：全屏窗口是穿透的，点击检测靠全局鼠标钩子（学 WINTER 的做法）
- 🕐 **偶尔自己跳**：随机 3~10 秒一次自主小跳
- 🔒 **不打扰**：不抢焦点、不占任务栏、点不透它背后的窗口，只有托盘图标

## 🎁 下载

直接下载 [RainyFrog.exe](./RainyFrog.exe)（约 1.8MB，单文件，无需安装）：

- 无任何外部依赖（素材已嵌入 EXE）
- 不联网、不读文件、不写注册表
- Win10/Win11 x64 可用

首次运行如果 SmartScreen 拦截：**更多信息 → 仍要运行**（没买代码签名证书的缘故）。

## 🛠️ 自己编译

需要 [Go 1.21+](https://go.dev/dl/)（无需任何 Windows 开发环境，交叉编译一条命令）：

```bash
git clone https://github.com/xiese/RAINY_FROG.git
cd RAINY_FROG
GOOS=windows GOARCH=amd64 go build -ldflags "-H windowsgui -s -w" -o RainyFrog.exe .
```

## 📖 它是怎么做的（架构）

沿用 WINTER_IS_COMING 的四步骨架，把"雪"换成"雨"，把"窗口积雪高度图"换成"雨中青蛙"：

| 模块 | 做法 |
|---|---|
| 画布 | `WS_EX_LAYERED\|TRANSPARENT\|NOACTIVATE\|TOPMOST` 全屏窗口 + `UpdateLayeredWindow` 逐帧上屏 |
| 上屏 | 帧缓冲是纯 Go 切片（PARGB），经 **GDI+**（`GdipCreateBitmapFromScan0` 包装自有内存 → `GdipCreateHBITMAPFromBitmap`）转 HBITMAP——不走 `CreateDIBSection`（部分云电脑/管控环境会钩掉它导致画面不上屏，实测遇到） |
| 雨滴 | 对象池数组 + 换尾删除，每帧最多补 8 滴（避免一排出现）；三层视差参数直接抄 WINTER 的结构 |
| 青蛙 | `go:embed` 嵌入两张 PNG（idle / jump），标准库解码转预乘 ARGB，软件缩放绘制 |
| 交互 | `WH_MOUSE_LL` 低级鼠标钩子拿全局点击位置（穿透窗口自己收不到鼠标事件） |
| DPI | 启动即 `SetProcessDPIAware`，125% 缩放下也像素对齐 |
| 句柄 | Win64 下 GDI/USER 句柄统一截断回 32 位（防符号扩展导致 INVALID_HANDLE 静默失败） |

排障日志：`%TEMP%\RainyFrog.log`（渲染失败时自动写）。调试模式：`RainyFrog.exe --shot` 会跑 3 秒后把自渲染帧导出到 `C:\zcode-reg\frame_dump.png` 并退出。

## 🎨 换素材 / 调参数

- **换青蛙**：替换 `frog_idle.png`（待机）和 `frog_jump.png`（跳跃，姿势最好侧向伸展）后重新编译即可
- **调参数**：`main.go` 顶部配置区——雨量 `targetRain`、雨速 `rainSpeed`、青蛙跳跃力 `frogJumpV`、重力 `gravity`、青蛙大小 `frogW/frogH`
- **托盘菜单**：右键托盘图标可以切换 小雨/中雨/大雨、暂停、退出

## 📁 目录

```
RAINY_FROG/
├── main.go            # 全部逻辑（约 700 行，单文件）
├── frog_idle.png      # 青蛙待机素材（AI 生成，已去背景）
├── frog_jump.png      # 青蛙跳跃素材（AI 生成，已去背景）
├── frog_idle@2x.png   # 高分屏备用（未用到，留着）
├── go.mod
└── README.md
```

## 💙 License

MIT
