// RAINY_FROG — 轻雨 + 一只小绿蛙 ☔🐸
// 架构参考 yike-shi/WINTER_IS_COMING（windows/Program.cs）：
//   透明穿透全屏分层窗口 + 雨滴对象池 + 三层视差 + 全局鼠标钩子。
// Go + pure Win32 syscall，素材在构建期用 go:embed 嵌入。
// Build: GOOS=windows GOARCH=amd64 go build -ldflags "-H windowsgui -s -w" -o RainyFrog.exe
package main

import (
	"bytes"
	_ "embed"
	"fmt"
	imgpkg "image"
	"image/png"
	"math"
	"math/rand"
	"os"
	"runtime"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
var procSetProcessDPIAware = user32.NewProc("SetProcessDPIAware")
var procGetLastError = kernel32.NewProc("GetLastError")

// GDI+（绕开被云电脑安全软件钩掉的 gdi32!CreateDIBSection/SetDIBits 写通道）
var (
	gdiplus                      = syscall.NewLazyDLL("gdiplus.dll")
	procGdiplusStartup           = gdiplus.NewProc("GdiplusStartup")
	procGdiplusShutdown          = gdiplus.NewProc("GdiplusShutdown")
	procGdipCreateBitmapFromScan0 = gdiplus.NewProc("GdipCreateBitmapFromScan0")
	procGdipCreateHBITMAPFromBitmap = gdiplus.NewProc("GdipCreateHBITMAPFromBitmap")
	procGdipDisposeImage         = gdiplus.NewProc("GdipDisposeImage")
)

const pixelFormat32bppPARGB = 0x26200A

type gdiplusStartupInput struct {
	GdiplusVersion           uint32
	DebugEventCallback       uintptr
	SuppressBackgroundThread uint32
	SuppressExternalCodecs   uint32
}

var gdiplusToken uintptr

var (
	shotMode   bool
	shotFrames int
	ulwFails   int
)

// ===== 素材（构建期嵌入）=====
//go:embed frog_idle.png
var frogIdlePNG []byte

//go:embed frog_jump.png
var frogJumpPNG []byte

// ===== 配置 =====
var (
	targetRain  = 380      // 同屏雨滴数
	rainSpeed   = 1.6      // 雨速倍率
	gravity     = 1800.0   // px/s^2
	frogJumpV   = 620.0    // 起跳初速
	frogW, frogH = 116.0, 104.0
)

// ===== Win32 =====
var (
	user32 = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	gdi32 = syscall.NewLazyDLL("gdi32.dll")
	shell32 = syscall.NewLazyDLL("shell32.dll")

	procGetSystemMetrics = user32.NewProc("GetSystemMetrics")
	procCreateWindowEx   = user32.NewProc("CreateWindowExW")
	procDefWindowProc    = user32.NewProc("DefWindowProcW")
	procRegisterClassEx  = user32.NewProc("RegisterClassExW")
	procShowWindow       = user32.NewProc("ShowWindow")
	procSetTimer         = user32.NewProc("SetTimer")
	procKillTimer        = user32.NewProc("KillTimer")
	procGetMessage       = user32.NewProc("GetMessageW")
	procTranslateMessage = user32.NewProc("TranslateMessage")
	procDispatchMessage  = user32.NewProc("DispatchMessageW")
	procPostQuitMessage  = user32.NewProc("PostQuitMessage")
	procDestroyWindow    = user32.NewProc("DestroyWindow")
	procUpdateLayeredWindow = user32.NewProc("UpdateLayeredWindow")
	procGetDC            = user32.NewProc("GetDC")
	procReleaseDC        = user32.NewProc("ReleaseDC")
	procCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	procDeleteDC         = gdi32.NewProc("DeleteDC")
	procCreateDIBSection = gdi32.NewProc("CreateDIBSection")
	procDeleteObject     = gdi32.NewProc("DeleteObject")
	procSelectObject     = gdi32.NewProc("SelectObject")
	procSetWindowsHookEx = user32.NewProc("SetWindowsHookExW")
	procUnhookWindowsHookEx = user32.NewProc("UnhookWindowsHookEx")
	procCallNextHookEx   = user32.NewProc("CallNextHookEx")
	procGetCursorPos     = user32.NewProc("GetCursorPos")
	procLoadImageW       = user32.NewProc("LoadImageW")
	procShell_NotifyIconW = shell32.NewProc("Shell_NotifyIconW")
	procCreatePopupMenu  = user32.NewProc("CreatePopupMenu")
	procAppendMenuW      = user32.NewProc("AppendMenuW")
	procTrackPopupMenu   = user32.NewProc("TrackPopupMenu")
	procDestroyMenu      = user32.NewProc("DestroyMenu")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procGetWindowRect    = user32.NewProc("GetWindowRect")
	procGetMessageExtraInfo = user32.NewProc("GetMessageExtraInfo")
	procSetWindowLong    = user32.NewProc("SetWindowLongPtrW")
)

const (
	WS_EX_LAYERED    = 0x00080000
	WS_EX_TRANSPARENT = 0x00000020
	WS_EX_NOACTIVATE = 0x08000000
	WS_EX_TOOLWINDOW = 0x00000080
	WS_EX_TOPMOST    = 0x00000008
	WS_POPUP         = 0x80000000

	WM_DESTROY       = 0x0002
	WM_TIMER         = 0x0113
	WM_COMMAND       = 0x0111
	WM_CLOSE         = 0x0010
	WM_USER          = 0x0400
	WM_RBUTTONUP     = 0x0205
	WM_CONTEXTMENU   = 0x007B
	WM_LBUTTONDOWN   = 0x0201
	WM_TRAYICON      = WM_USER + 1
	HTNOWHERE        = 0

	SM_CXSCREEN = 0
	SM_CYSCREEN = 1

	AC_SRC_OVER  = 0
	AC_SRC_ALPHA = 1
	ULW_ALPHA    = 2

	WH_MOUSE_LL = 14

	NIM_ADD    = 0
	NIM_MODIFY = 1
	NIM_DELETE = 2

	NIF_ICON = 0x2
	NIF_MESSAGE = 0x1
	NIF_TIP = 0x4

	IDM_QUIT  = 100
	IDM_PAUSE = 101
	IDM_LIGHT = 102
	IDM_MED   = 16003
	IDM_HEAVY = 104
)

type POINT struct{ X, Y int32 }
type RECT struct{ Left, Top, Right, Bottom int32 }
type SIZE struct{ CX, CY int32 }

type MSG struct {
	HWND    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      POINT
}

type WNDCLASSEXW struct {
	CbSize         uint32
	Style          uint32
	LpfnWndProc    uintptr
	CbClsExtra     int32
	CbWndExtra     int32
	HInstance      syscall.Handle
	HIcon          syscall.Handle
	HCursor        syscall.Handle
	HbrBackground  syscall.Handle
	LpszMenuName   *uint16
	LpszClassName  *uint16
	HIconSm        syscall.Handle
}
type MSLLHOOKSTRUCT struct {
	Pt          POINT
	MouseData   uint32
	Flags       uint32
	Time        uint32
	DwExtraInfo uintptr
}

type BLENDFUNCTION struct {
	BlendOp, BlendFlags, SourceConstantAlpha, AlphaFormat byte
}

type NOTIFYICONDATAW struct {
	CbSize           uint32
	HWnd             syscall.Handle
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            syscall.Handle
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         syscall.GUID
	HBalloonIcon     syscall.Handle
}

// ===== 全局状态 =====
var (
	gW, gH     int
	gPix       []uint32     // w*h ARGB（已预乘）
	memDC      syscall.Handle
	memBM      syscall.Handle
	gHwnd      uintptr
	paused     bool
	gClicks    int32
	gMouse     POINT
	hookRef    uintptr
	rain       []RainDrop
	rainAlive  int
	frog       Frog
	groundY    float64
	frogIdleARGB []uint32
	frogJumpARGB []uint32
	frogIdleW, frogIdleH int
	frogJumpW, frogJumpH int
)

// ===== 雨滴 =====
type RainDrop struct {
	x, y, len, vx, vy, alpha float64
	layer                    int
}

// ===== 雨滴 =====
func spawnRain() {
	if rainAlive >= len(rain) { return }
	r := &rain[rainAlive]
	rainAlive++
	roll := rand.Float64()
	li := 0
	if roll >= 0.75 { li = 2 } else if roll >= 0.45 { li = 1 }
	spd := []float64{520, 780, 1150}
	alp := []float64{0.30, 0.48, 0.65}
	ln  := []float64{7, 12, 19}
	r.layer = li
	r.vy = spd[li] * rainSpeed * (0.8 + 0.4*rand.Float64())
	r.vx = 70 + 50*rand.Float64()      // 微风：斜落
	r.len = ln[li] * (0.85 + 0.3*rand.Float64())
	r.alpha = alp[li]
	r.x = rand.Float64()*(float64(gW)+240) - 120
	r.y = -30 - 40*rand.Float64()
}

// ===== 青蛙 =====
type Frog struct {
	x, y        float64 // x=左边缘, y=脚底
	vx, vy      float64
	jumping     bool
	facingRight bool
	spriteJump  bool
	nextHop     float64
	squash      float64
}

func frogHop() {
	if frog.jumping { return }
	frog.jumping = true
	frog.spriteJump = true
	dir := 1.0
	if rand.Float64() < 0.5 { dir = -1 }
	frog.vx = dir * (150 + 170*rand.Float64())
	frog.vy = -frogJumpV * (0.75 + 0.3*rand.Float64())
	frog.facingRight = frog.vx > 0
}

// ===== 鼠标钩子 =====
func mouseHookProc(nCode int32, wParam uintptr, lParam uintptr) uintptr {
	if nCode >= 0 {
		m := (*MSLLHOOKSTRUCT)(unsafe.Pointer(lParam))
		gMouse.X, gMouse.Y = m.Pt.X, m.Pt.Y
		if wParam == WM_LBUTTONDOWN {
			atomic.AddInt32(&gClicks, 1)
		}
	}
	r, _, _ := procCallNextHookEx.Call(0, uintptr(nCode), wParam, lParam)
	return r
}

// ===== 世界更新 =====
func stepWorld(dt float64) {
	if !paused {
		// 雨滴推进（swap-delete 紧凑数组）
		for i := 0; i < rainAlive; {
			r := &rain[i]
			r.x += r.vx * dt
			r.y += r.vy * dt
			if r.y > float64(gH)+5 || r.x > float64(gW)+150 {
				rain[i] = rain[rainAlive-1]
				rainAlive--
				continue
			}
			i++
		}
		deficit := targetRain - rainAlive
		if deficit > 8 { deficit = 8 }
		for k := 0; k < deficit; k++ { spawnRain() }
	}
	// 青蛙物理
	if frog.jumping {
		frog.vy += gravity * dt
		frog.x += frog.vx * dt
		frog.y += frog.vy * dt
		if frog.x < -40 { frog.x = -40; frog.vx = -frog.vx * 0.5 }
		if frog.x > float64(gW)-frogW+40 { frog.x = float64(gW) - frogW + 40; frog.vx = -frog.vx * 0.5 }
		if frog.vy > 0 && frog.y >= groundY {
			frog.y = groundY
			frog.jumping = false
			frog.spriteJump = false
			frog.squash = 1.0
			frog.nextHop = 3.0 + 7.0*rand.Float64()
		}
	} else {
		frog.nextHop -= dt
		if frog.nextHop <= 0 { frogHop() }
	}
	if frog.squash > 0 {
		frog.squash *= 1.0 - 6.0*dt
		if frog.squash < 0.001 { frog.squash = 0 }
	}
}

func handleClicks() {
	n := atomic.SwapInt32(&gClicks, 0)
	if n <= 0 { return }
	cx, cy := int(gMouse.X), int(gMouse.Y)
	if cx >= int(frog.x) && cx <= int(frog.x+frogW) && cy >= int(frog.y-frogH) && cy <= int(frog.y) {
		frogHop()
	}
}

// ===== 渲染 =====
func blendPixel(dst *uint32, src uint32) {
	da := int(*dst >> 24)
	sa := int(src >> 24)
	if sa == 0 { return }
	outa := sa + da*(255-sa)/255
	if outa == 0 { *dst = 0; return }
	dr, dg, db := int(*dst>>16)&255, int(*dst>>8)&255, int(*dst)&255
	sr, sg, sb := int(src>>16)&255, int(src>>8)&255, int(src&255)
	or := (sr*255 + dr*da*(255-sa)/255) / outa
	og := (sg*255 + dg*da*(255-sa)/255) / outa
	og = og
	_ = og
	ob := (sb*255 + db*da*(255-sa)/255) / outa
	*dst = uint32(outa<<24 | or<<16 | og<<8 | ob)
}

func drawRain(buf []uint32, w, h int) {
	for i := 0; i < rainAlive; i++ {
		r := &rain[i]
		alpha := int(r.alpha * 255)
		if alpha < 8 { continue }
		mag := math.Sqrt(r.vx*r.vx + r.vy*r.vy)
		ux, uy := r.vx/mag, r.vy/mag
		steps := int(r.len * 2)
		if steps < 2 { steps = 2 }
		for s := 0; s <= steps; s++ {
			f := float64(s) / float64(steps)
			px := int(r.x - ux*r.len*f)
			py := int(r.y - uy*r.len*f)
			if px < 0 || px >= w || py < 0 || py >= h { continue }
			sa := uint32(alpha)
			premul := sa<<24 | (uint32(0xB8*sa/255) << 16) | (uint32(0xC8*sa/255) << 8) | uint32(0xD8*sa/255)
			blendPixel(&buf[py*w+px], premul)
		}
	}
}

// 绘制精灵（缩放 + 翻转 + 落地压扁）
func drawSprite(buf []uint32, w, h int, sp []uint32, sw, sh int, dx, dy, dw, dh float64, flip bool, squash float64) {
	if sp == nil { return }
	sy := dy + dh*squash*0.25
	shh := dh * (1.0 - squash*0.2)
	x0, y0 := int(dx), int(sy)
	x1, y1 := int(dx+dw), int(sy+shh)
	if x0 < 0 { x0 = 0 }
	if y0 < 0 { y0 = 0 }
	if x1 > w { x1 = w }
	if y1 > h { y1 = h }
	for py := y0; py < y1; py++ {
		for px := x0; px < x1; px++ {
			u := (float64(px) - dx) / dw
			v := (float64(py) - sy) / shh
			if u < 0 || u >= 1 || v < 1e-9 || v > 1 { continue }
			if flip { u = 1.0 - u }
			sx, sy2 := int(u*float64(sw)), int(v*float64(sh))
			if sx >= sw { sx = sw - 1 }
			if sy2 >= sh { sy2 = sh - 1 }
			blendPixel(&buf[py*w+px], sp[sy2*sw+sx])
		}
	}
}

// 地面积水反光
func drawGround(buf []uint32, w, h int) {
	y0 := int(groundY)
	if y0 < 0 { y0 = 0 }
	for y := y0; y < h; y++ {
		f := (float64(y) - groundY) / float64(h - int(groundY))
		if f > 1 { f = 1 }
		a := uint32(26 * (1.0 - f))
		col := a<<24 | (0x40*a/255)<<16 | (0x60*a/255)<<8 | (0x80*a/255)
		row := buf[y*w : y*w+w]
		for x := range row {
			blendPixel(&row[x], col)
		}
	}
}

// ===== 帧上屏 =====
func renderFrame() {
	w, h := gW, gH
	buf := gPix
	if buf == nil || memDC == 0 {
		return
	}
	for i := range buf { buf[i] = 0 }
	drawGround(buf, w, h)
	drawRain(buf, w, h)
	sp, sw, sh := frogIdleARGB, frogIdleW, frogIdleH
	if frog.spriteJump { sp, sw, sh = frogJumpARGB, frogJumpW, frogJumpH }
	drawSprite(buf, w, h, sp, sw, sh, frog.x, frog.y-frogH, frogW, frogH, !frog.facingRight, frog.squash)

	// gPix（PARGB）→ GDI+ 转 HBITMAP → 选进 memDC
	var gdiBmp uintptr
	st, _, _ := procGdipCreateBitmapFromScan0.Call(uintptr(w), uintptr(h), uintptr(w)*4,
		pixelFormat32bppPARGB, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&gdiBmp)))
	if st != 0 || gdiBmp == 0 {
		if ulwFails < 10 {
			ulwFails++
			logf("GdipCreateBitmapFromScan0 fail st=%d size=%dx%d", st, w, h)
		}
		return
	}
	var hbm uintptr
	st2, _, _ := procGdipCreateHBITMAPFromBitmap.Call(gdiBmp, uintptr(unsafe.Pointer(&hbm)), 0)
	procGdipDisposeImage.Call(gdiBmp)
	if st2 != 0 || hbm == 0 {
		if ulwFails < 10 {
			ulwFails++
			logf("GdipCreateHBITMAPFromBitmap fail st=%d", st2)
		}
		return
	}
	hbm = h32(hbm)
	oldR, _, _ := procSelectObject.Call(uintptr(memDC), hbm)
	old := h32(oldR)

	ptSrc := POINT{0, 0}
	size := SIZE{int32(w), int32(h)}
	bf := BLENDFUNCTION{AC_SRC_OVER, 0, 255, AC_SRC_ALPHA}
	r1, _, e := procUpdateLayeredWindow.Call(gHwnd, 0, 0, uintptr(unsafe.Pointer(&size)),
		uintptr(memDC), uintptr(unsafe.Pointer(&ptSrc)), 0, uintptr(unsafe.Pointer(&bf)), ULW_ALPHA)
	if r1 == 0 {
		if ulwFails < 10 {
			ulwFails++
			if en, ok := e.(syscall.Errno); ok {
				logf("ULW FAIL #%d err=%d size=%dx%d", ulwFails, en, w, h)
			} else {
				logf("ULW FAIL #%d size=%dx%d", ulwFails, w, h)
			}
		}
	} else if ulwFails == 0 {
		logf("ULW ok size=%dx%d", w, h)
		ulwFails = -1000
	}
	// ULW 完成（DC 已拷贝）→ 删旧位图；hbm 留在 DC 里下一帧换
	if old != 0 && old != hbm {
		procDeleteObject.Call(old)
	} else if old == 0 {
		// 第一次：hbm 自己就是现役，别删
	}
}

func resize() {
	var rc RECT
	procGetWindowRect.Call(gHwnd, uintptr(unsafe.Pointer(&rc)))
	nw, nh := int(rc.Right-rc.Left), int(rc.Bottom-rc.Top)
	if (nw == gW && nh == gH && gPix != nil) || nw <= 0 || nh <= 0 { return }
	if nw == gW && nh == gH && gPix == nil {
		// 尺寸没变但上次 DIB 失败：限流重试（每 30 帧一次），别每帧重建泄漏 GDI 对象
		retryTick++
		if retryTick%30 != 0 { return }
	}
	gW, gH = nw, nh
	groundY = float64(gH) - 30
	rebuildBackbuffer()
	if frog.x == 0 && frog.y == 0 {
		frog.x = float64(gW) * 0.4
		frog.y = groundY
		frog.nextHop = 3.0 + 5.0*rand.Float64()
	} else if frog.y > groundY {
		frog.y = groundY
	}
}

var initDone bool
var lastTick time.Time
var retryTick int

func pump() {
	now := time.Now()
	dt := now.Sub(lastTick).Seconds()
	lastTick = now
	if dt > 0.1 { dt = 0.1 }
	if dt <= 0 { return }
	resize()
	handleClicks()
	stepWorld(dt)
	renderFrame()
	if shotMode {
		shotFrames++
		if shotFrames >= 200 { // ~3s
			dumpFrame(`C:\zcode-reg\frame_dump.png`)
			procPostQuitMessage.Call(0)
		}
	}
}

// 把渲染缓冲直接存 PNG（调试用：看自己画了什么）
func dumpFrame(path string) {
	if gPix == nil {
		logf("dump: gPix nil")
		return
	}
	img := imgpkg.NewNRGBA(imgpkg.Rect(0, 0, gW, gH))
	for i, px := range gPix {
		a := px >> 24
		var r, g, b uint8
		if a > 0 {
			r = uint8(min(255, int((px>>16&255)*255/uint32(a))))
			g = uint8(min(255, int((px>>8&255)*255/uint32(a))))
			b = uint8(min(255, int((px&255)*255/uint32(a))))
		}
		img.Pix[i*4+0] = r
		img.Pix[i*4+1] = g
		img.Pix[i*4+2] = b
		img.Pix[i*4+3] = uint8(a)
	}
	f, err := os.Create(path)
	if err != nil {
		logf("dump create fail: %v", err)
		return
	}
	if err := png.Encode(f, img); err != nil {
		logf("dump encode fail: %v", err)
	}
	f.Close()
	logf("frame dumped: %s %dx%d frog=(%.0f,%.0f) rain=%d", path, gW, gH, frog.x, frog.y, rainAlive)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// ===== PNG 解码（无依赖小解码器，仅支持我们要的 PNG）=====
// 实际上纯 Go 解 PNG 需要带 zlib —— 直接用 image/png 标准库！
func decodeSprites() {
	// 留给 main：用标准库 image/png 解码后转预乘 ARGB
}

func main() {
	runtime.LockOSThread()
	procSetProcessDPIAware.Call() // 关键：DPI 感知，避免 125% 缩放虚拟化
	for _, a := range os.Args {
		if a == "--shot" {
			shotMode = true
		}
	}
	// GDI+ 启动
	var si gdiplusStartupInput
	si.GdiplusVersion = 1
	var out uintptr
	st, _, _ := procGdiplusStartup.Call(uintptr(unsafe.Pointer(&gdiplusToken)), uintptr(unsafe.Pointer(&si)), uintptr(unsafe.Pointer(&out)))
	if st != 0 {
		logf("GdiplusStartup fail st=%d", st)
	}
	rand.Seed(time.Now().UnixNano())

	// 解码素材
	idle, iw, ih := decodePNGStd(frogIdlePNG)
	frogIdleARGB, frogIdleW, frogIdleH = idle, iw, ih
	jump, jw, jh := decodePNGStd(frogJumpPNG)
	frogJumpARGB, frogJumpW, frogJumpH = jump, jw, jh

	rain = make([]RainDrop, 1024)

	w, h := screenW(), screenH()
	createWindow(w, h)
	setupTray()
	installHook()
	// 渲染定时器：15ms ≈ 66fps
	procSetTimer.Call(gHwnd, 1, 15, 0)
	lastTick = time.Now()

	var msg MSG
	for {
		r, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 { break }
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		_, _, _ = procDispatchMessage.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func screenW() int {
	r, _, _ := procGetSystemMetrics.Call(SM_CXSCREEN)
	return int(int32(r))
}
func screenH() int {
	r, _, _ := procGetSystemMetrics.Call(SM_CYSCREEN)
	return int(int32(r))
}

func createWindow(w, h int) {
	className := toUTF16("RainyFrogWnd")
	wndProcCallback = syscall.NewCallback(func(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
		return wndProc(hwnd, msg, wParam, lParam)
	})
	// 先定下画布尺寸，再建窗口与缓冲（修复：原版在 gW/gH=0 时建 DIB → CreateDIBSection
	// 返回 NULL → 切片 nil 指针 panic 崩溃）
	gW, gH = w, h
	groundY = float64(gH) - 30
	r, _, _ := procGetModuleHandleW.Call(0)
	hInstance = syscall.Handle(h32(r))
	wc := WNDCLASSEXW{
		CbSize:         uint32(unsafe.Sizeof(WNDCLASSEXW{})),
		Style:          3, // CS_HREDRAW|CS_VREDRAW
		LpfnWndProc:    wndProcCallback,
		HInstance:      hInstance,
		LpszClassName:  className,
	}
	procRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc)))
	exStyle := uintptr(WS_EX_LAYERED | WS_EX_TRANSPARENT | WS_EX_NOACTIVATE | WS_EX_TOOLWINDOW | WS_EX_TOPMOST)
	gHwnd, _, _ = procCreateWindowEx.Call(
		exStyle,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(toUTF16("RainyFrog"))),
		uintptr(WS_POPUP),
		0, 0, uintptr(w), uintptr(h),
		0, 0, uintptr(hInstance), 0)
	gHwnd = h32(gHwnd)
	if gHwnd == 0 {
		rc, _, _ := procGetLastError.Call()
		logf("CreateWindow FAIL err=%d hInst=%x", rc, uintptr(hInstance))
	}
	procShowWindow.Call(gHwnd, 4) // SW_SHOWNOACTIVATE（原版误传 7=最小化）
	rebuildBackbuffer()
	initFrog()
}

func initFrog() {
	if frog.x == 0 && frog.y == 0 && gW > 0 {
		frog.x = float64(gW) * 0.4
		frog.y = groundY
		frog.nextHop = 3.0 + 5.0*rand.Float64()
	}
}

var (
	wndProcCallback uintptr
	hInstance       syscall.Handle
	memBM2Note      = "memBM 已废弃：GDI+ 路线不再用 DIB section"
)

func setupTray() {
	nid := &NOTIFYICONDATAW{}
	nid.CbSize = uint32(unsafe.Sizeof(*nid))
	nid.HWnd = syscall.Handle(gHwnd)
	nid.UID = 1
	nid.UFlags = NIF_ICON | NIF_MESSAGE | NIF_TIP
	nid.UCallbackMessage = WM_TRAYICON
	hIcon, _, _ := procLoadImageW.Call(0, 32512, 1, 0, 0, 0x8040) // IDI_APPLICATION, IMAGE_ICON, LR_SHARED|LR_DEFAULTSIZE
	nid.HIcon = syscall.Handle(h32(hIcon))
	copyUTF16(&nid.SzTip, "☔ RainyFrog — 右键菜单")
	procShell_NotifyIconW.Call(NIM_ADD, uintptr(unsafe.Pointer(nid)))
}

var trayNID *NOTIFYICONDATAW

func installHook() {
	hookProcCallback = syscall.NewCallback(mouseHookProc)
	hr, _, _ := procSetWindowsHookEx.Call(WH_MOUSE_LL, hookProcCallback, 0, 0)
	hookRef = h32(hr)
}

var hookProcCallback uintptr

func wndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case WM_TIMER:
		pump()
		return 0
	case WM_TRAYICON:
		if lParam == WM_RBUTTONUP || lParam == WM_CONTEXTMENU {
			showMenu()
		}
		return 0
	case WM_COMMAND:
		switch wParam & 0xFFFF {
		case IDM_QUIT:
			procDestroyWindow.Call(hwnd)
			return 0
		case IDM_PAUSE:
			paused = !paused
			return 0
		case IDM_LIGHT:
			targetRain = 150
			return 0
		case IDM_MED:
			targetRain = 380
			return 0
		case IDM_HEAVY:
			targetRain = 650
			return 0
		}
		return 0
	case WM_DESTROY:
		procShell_NotifyIconW.Call(NIM_DELETE, uintptr(unsafe.Pointer(trayNID)))
		procUnhookWindowsHookEx.Call(hookRef)
		procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

func showMenu() {
	var pt POINT
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	menu, _, _ := procCreatePopupMenu.Call()
	pauseText := "暂停下雨"
	if paused { pauseText = "继续下雨" }
	procAppendMenuW.Call(menu, 0, IDM_PAUSE, uintptr(unsafe.Pointer(toUTF16(pauseText))))
	procAppendMenuW.Call(menu, 0, IDM_LIGHT, uintptr(unsafe.Pointer(toUTF16("小雨"))))
	procAppendMenuW.Call(menu, 0, IDM_MED, uintptr(unsafe.Pointer(toUTF16("中雨"))))
	procAppendMenuW.Call(menu, 0, IDM_HEAVY, uintptr(unsafe.Pointer(toUTF16("大雨"))))
	procAppendMenuW.Call(menu, 0x800, 0, 0) // MF_SEPARATOR
	procAppendMenuW.Call(menu, 0, IDM_QUIT, uintptr(unsafe.Pointer(toUTF16("退出"))))
	procSetForegroundWindow.Call(gHwnd)
	procTrackPopupMenu.Call(menu, 0, uintptr(pt.X), uintptr(pt.Y), 0, gHwnd, 0)
	procDestroyMenu.Call(menu)
}

// h32：GDI/USER 句柄在 Win64 上是 32 位值；某些 API 返回时被符号扩展成 64 位
// （高 32 位变 0xffffffff），直接传回去会 INVALID_HANDLE 静默失败——统一截断。
func h32(v uintptr) uintptr { return v & 0xFFFFFFFF }

// createCompatibleDC wrapper（返回值截断到 32 位）
func createCompatibleDCRet(dc uintptr) uintptr {
	r, _, _ := procCreateCompatibleDC.Call(dc)
	return h32(r)
}

// ===== 背景缓冲（gPix 为纯 Go 切片；每帧经 GDI+ 转 HBITMAP 上屏）=====
func rebuildBackbuffer() {
	if memDC != 0 {
		procDeleteDC.Call(uintptr(memDC))
		memDC = 0
	}
	sdcR, _, _ := procGetDC.Call(0)
	sdc := h32(sdcR)
	memDC = syscall.Handle(createCompatibleDCRet(sdc))
	procReleaseDC.Call(0, sdc)
	if gW*gH <= 0 {
		logf("backbuffer: bad size %dx%d", gW, gH)
		gPix = nil
		return
	}
	gPix = make([]uint32, gW*gH)
}

// 错误日志：%TEMP%\RainyFrog.log（远程排障用）
func logf(format string, args ...interface{}) {
	dir := os.TempDir()
	if f, err := os.OpenFile(dir+string(os.PathSeparator)+"RainyFrog.log",
		os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644); err == nil {
		fmt.Fprintf(f, time.Now().Format("15:04:05 ")+" "+format+"\n", args...)
		f.Close()
	}
}

const maxPix = 16 * 1024 * 1024

// ===== 工具 =====
func toUTF16(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

func copyUTF16(dst *[128]uint16, s string) {
	u, _ := syscall.UTF16FromString(s)
	for i := 0; i < len(u) && i < 128; i++ {
		dst[i] = u[i]
	}
}

func procPostQuitMessage0() {}

// ===== PNG 解码：标准库 image/png =====
func decodePNGStd(data []byte) ([]uint32, int, int) {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		panic("decode png: " + err.Error())
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	out := make([]uint32, w*h)
	// NRGBA → 预乘 ARGB（Windows DIB 字节序 BGRA，存成 uint32 即 ARGB little-endian）
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, b, a := img.At(x, y).RGBA()
			rr, gg, bb, aa := uint32(r>>8), uint32(g>>8), uint32(b>>8), uint32(a>>8)
			// DIB 内存里 32bpp 是 BGRA 字节序；uint32 = A<<24 | R<<16 | G<<8 | B 在小端机上正好
			out[y*w+x] = aa<<24 | (rr*aa/255)<<16 | (gg*aa/255)<<8 | (bb*aa/255)
		}
	}
	return out, w, h
}

// fmt 占位（未用则删）
var _ = fmt.Sprintf
