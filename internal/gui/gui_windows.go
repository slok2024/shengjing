//go:build windows

// Package gui 提供原生 Win32 的「圣言 · 服务控制台」窗口：
// 用于选择数据库、配置监听地址（本机 / 局域网 0.0.0.0）、端口、并发数与连接池，
// 启停服务、打开浏览器研读界面、备份数据库并查看运行日志。
// 研读界面本身由系统默认浏览器承载，不在此窗口中渲染。
package gui

import (
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"

	"shengyan/internal/ctrl"
)

// PanelOptions 是创建服务控制台窗口的选项。
type PanelOptions struct {
	Controller *ctrl.Controller
	Title      string
	IconID     uint
}

// ErrUnsupported 表示当前平台不支持原生控制台窗口。
var ErrUnsupported = errors.New("原生服务控制台仅支持 Windows")

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	comdlg32 = windows.NewLazySystemDLL("comdlg32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procRegisterClassExW      = user32.NewProc("RegisterClassExW")
	procUnregisterClassW      = user32.NewProc("UnregisterClassW")
	procCreateWindowExW       = user32.NewProc("CreateWindowExW")
	procDefWindowProcW        = user32.NewProc("DefWindowProcW")
	procShowWindow            = user32.NewProc("ShowWindow")
	procUpdateWindow          = user32.NewProc("UpdateWindow")
	procGetMessageW           = user32.NewProc("GetMessageW")
	procTranslateMessage      = user32.NewProc("TranslateMessage")
	procDispatchMessageW      = user32.NewProc("DispatchMessageW")
	procIsDialogMessageW      = user32.NewProc("IsDialogMessageW")
	procPostQuitMessage       = user32.NewProc("PostQuitMessage")
	procDestroyWindow         = user32.NewProc("DestroyWindow")
	procSetWindowTextW        = user32.NewProc("SetWindowTextW")
	procGetWindowTextW        = user32.NewProc("GetWindowTextW")
	procGetWindowTextLengthW  = user32.NewProc("GetWindowTextLengthW")
	procSendMessageW          = user32.NewProc("SendMessageW")
	procPostMessageW          = user32.NewProc("PostMessageW")
	procSetTimer              = user32.NewProc("SetTimer")
	procKillTimer             = user32.NewProc("KillTimer")
	procGetSysColor           = user32.NewProc("GetSysColor")
	procGetSysColorBrush      = user32.NewProc("GetSysColorBrush")
	procGetSystemMetrics      = user32.NewProc("GetSystemMetrics")
	procSystemParametersInfoW = user32.NewProc("SystemParametersInfoW")
	procAdjustWindowRectEx    = user32.NewProc("AdjustWindowRectEx")
	procEnableWindow          = user32.NewProc("EnableWindow")
	procSetFocus              = user32.NewProc("SetFocus")
	procSetForegroundWindow   = user32.NewProc("SetForegroundWindow")
	procLoadIconW             = user32.NewProc("LoadIconW")
	procLoadCursorW           = user32.NewProc("LoadCursorW")
	procSetCursor             = user32.NewProc("SetCursor")
	procMessageBoxW           = user32.NewProc("MessageBoxW")
	procGetDC                 = user32.NewProc("GetDC")
	procReleaseDC             = user32.NewProc("ReleaseDC")
	procBeginPaint            = user32.NewProc("BeginPaint")
	procEndPaint              = user32.NewProc("EndPaint")
	procGetClientRect         = user32.NewProc("GetClientRect")
	procFillRect              = user32.NewProc("FillRect")

	procCreateFontW      = gdi32.NewProc("CreateFontW")
	procDeleteObject     = gdi32.NewProc("DeleteObject")
	procGetDeviceCaps    = gdi32.NewProc("GetDeviceCaps")
	procCreateSolidBrush = gdi32.NewProc("CreateSolidBrush")
	procGetStockObject   = gdi32.NewProc("GetStockObject")
	procSetTextColor     = gdi32.NewProc("SetTextColor")
	procSetBkColor       = gdi32.NewProc("SetBkColor")
	procSetBkMode        = gdi32.NewProc("SetBkMode")

	procGetOpenFileNameW = comdlg32.NewProc("GetOpenFileNameW")
	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")

	wndProcCallback = windows.NewCallback(panelWndProc)

	activePanels sync.Map // hwnd -> *panel
)

// ---------- Win32 常量 ----------

const (
	wmCreate         = 0x0001
	wmDestroy        = 0x0002
	wmClose          = 0x0010
	wmSetFocus       = 0x0007
	wmPaint          = 0x000F
	wmCommand        = 0x0111
	wmTimer          = 0x0113
	wmSetFont        = 0x0030
	wmGetTextLength  = 0x000E
	wmCtlColorBtn    = 0x0135
	wmCtlColorStatic = 0x0138
	wmCtlColorEdit   = 0x0133

	emSetSel      = 0x00B1
	emScrollCaret = 0x00B7
	emReplaceSel  = 0x00C2
	emSetReadOnly = 0x00CF
	emSetCue      = 0x1501

	bmGetCheck = 0x00F0
	bmSetCheck = 0x00F1
	bstChecked = 1

	bnClicked = 0

	wsOverlapped  = 0x00000000
	wsCaption     = 0x00C00000
	wsSysMenu     = 0x00080000
	wsMinimizeBox = 0x00020000
	wsClipChild   = 0x02000000
	wsClipSibling = 0x04000000
	wsVisible     = 0x10000000
	wsChild       = 0x40000000
	wsTabStop     = 0x00010000
	wsGroup       = 0x00020000
	wsBorder      = 0x00800000
	wsVScroll     = 0x00200000
	wsExAppWindow = 0x00040000

	bsPushButton    = 0x00000000
	bsDefPushButton = 0x00000001
	bsAutoCheckBox  = 0x00000003
	bsGroupBox      = 0x00000007
	bsAutoRadio     = 0x00000009

	esAutoHScroll = 0x0080
	esAutoVScroll = 0x0040
	esMultiline   = 0x0004
	esReadOnly    = 0x0800
	esWantTab     = 0x0000
	ssLeft        = 0x00000000
	ssLeftNoWrap  = 0x0000000C
	ssNoPrefix    = 0x00000080
	ssCenter      = 0x00000001

	swShow = 5

	mbOK           = 0x00000000
	mbIconError    = 0x00000010
	mbIconInfo     = 0x00000040
	mbIconQuestion = 0x00000020

	idOK     = 1
	idCancel = 2
)

// 控件 ID
const (
	idStart       = 1001
	idStop        = 1002
	idOpenBrowser = 1003
	idPickDB      = 1004
	idReloadDB    = 1005
	idApply       = 1006
	idDefaults    = 1007
	idBackup      = 1008
	idOpenDir     = 1009
	idRadioLocal  = 1011
	idRadioLAN    = 1012
	idAutoOpen    = 1013
	timerRefresh  = 1
)

// ---------- Win32 结构体 ----------

type point struct{ X, Y int32 }

type rect struct{ Left, Top, Right, Bottom int32 }

type wndClassEx struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type winMsg struct {
	hwnd     uintptr
	message  uint32
	wParam   uintptr
	lParam   uintptr
	time     uint32
	pt       point
	lPrivate uint32
}

type paintStruct struct {
	hdc         uintptr
	fErase      int32
	rcPaint     rect
	fRestore    int32
	fIncUpdate  int32
	rgbReserved [32]byte
}

type openFileName struct {
	lStructSize       uint32
	hwndOwner         uintptr
	hInstance         uintptr
	lpstrFilter       *uint16
	lpstrCustomFilter *uint16
	nMaxCustFilter    uint32
	nFilterIndex      uint32
	lpstrFile         *uint16
	nMaxFile          uint32
	lpstrFileTitle    *uint16
	nMaxFileTitle     uint32
	lpstrInitialDir   *uint16
	lpstrTitle        *uint16
	flags             uint32
	nFileOffset       uint16
	nFileExtension    uint16
	lpstrDefExt       *uint16
	lCustData         uintptr
	lpfnHook          uintptr
	lpTemplateName    *uint16
	pvReserved        unsafe.Pointer
	dwReserved        uint32
	flagsEx           uint32
}

// ---------- 面板 ----------

type panel struct {
	ctrl  *ctrl.Controller
	hwnd  uintptr
	hinst uintptr
	scale float64

	fonts   []uintptr
	brushes []uintptr

	brushBG     uintptr
	brushWhite  uintptr
	brushAccent uintptr
	brushHollow uintptr

	fTitle    uintptr
	fSub      uintptr
	fBody     uintptr
	fBodyBold uintptr
	fStatus   uintptr
	fSmall    uintptr
	fButton   uintptr
	fEdit     uintptr
	fLog      uintptr

	hTitle       uintptr
	hSub         uintptr
	hStatus      uintptr
	hLocalURL    uintptr
	hLanURL      uintptr
	hStats       uintptr
	hStart       uintptr
	hStop        uintptr
	hOpenBrowser uintptr
	hDBPath      uintptr
	hPickDB      uintptr
	hReloadDB    uintptr
	hDBInfo      uintptr
	hRadioLocal  uintptr
	hRadioLAN    uintptr
	hPort        uintptr
	hAutoOpen    uintptr
	hNetHint     uintptr
	hMaxConc     uintptr
	hPool        uintptr
	hPerfHint    uintptr
	hApply       uintptr
	hDefaults    uintptr
	hBackup      uintptr
	hOpenDir     uintptr
	hLog         uintptr

	statusKind   int // 0 停止 1 运行 2 异常
	labelCache   map[uintptr]string
	enabledCache map[uintptr]bool

	logSeq   uint64
	logBuf   []string
	logChars int
}

func (p *panel) s(v int) int { return int(float64(v)*p.scale + 0.5) }

func rgb(r, g, b int) uintptr { return uintptr(r) | uintptr(g)<<8 | uintptr(b)<<16 }

func defWindowProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return r
}

func panelWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	v, ok := activePanels.Load(hwnd)
	if !ok {
		return defWindowProc(hwnd, msg, wParam, lParam)
	}
	p := v.(*panel)
	switch msg {
	case wmCommand:
		if p.onCommand(int(wParam&0xffff), int((wParam>>16)&0xffff)) {
			return 0
		}
	case wmTimer:
		if wParam == timerRefresh {
			p.refresh()
			return 0
		}
	case wmCtlColorBtn, wmCtlColorStatic, wmCtlColorEdit:
		return p.onCtlColor(wParam, lParam)
	case wmPaint:
		p.onPaint()
		return 0
	case wmClose:
		p.ctrl.Stop()
		procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		procKillTimer.Call(hwnd, timerRefresh)
		activePanels.Delete(hwnd)
		procPostQuitMessage.Call(0)
		return 0
	}
	return defWindowProc(hwnd, msg, wParam, lParam)
}

func (p *panel) onPaint() {
	var ps paintStruct
	hdc, _, _ := procBeginPaint.Call(p.hwnd, uintptr(unsafe.Pointer(&ps)))
	if hdc == 0 {
		return
	}
	var cr rect
	procGetClientRect.Call(p.hwnd, uintptr(unsafe.Pointer(&cr)))
	h := p.s(1)
	if h < 1 {
		h = 1
	}
	line := rect{Left: 0, Top: int32(p.s(62)), Right: cr.Right, Bottom: int32(p.s(62) + h)}
	procFillRect.Call(hdc, uintptr(unsafe.Pointer(&line)), p.brushAccent)
	procEndPaint.Call(p.hwnd, uintptr(unsafe.Pointer(&ps)))
}

func (p *panel) onCtlColor(hdc, hctrl uintptr) uintptr {
	procSetBkMode.Call(hdc, 1) // TRANSPARENT
	// 页眉标题位于窗口底色（COLOR_BTNFACE）之上
	if hctrl == p.hTitle || hctrl == p.hSub {
		procSetBkColor.Call(hdc, rgb(240, 240, 240))
		if hctrl == p.hSub {
			procSetTextColor.Call(hdc, rgb(75, 85, 99))
		} else {
			procSetTextColor.Call(hdc, rgb(17, 24, 39))
		}
		return p.brushBG
	}
	// 分组框内部为白色卡片：输入框、日志、标签、单选/复选按钮统一使用白色背景
	procSetBkColor.Call(hdc, rgb(255, 255, 255))
	switch hctrl {
	case p.hLog:
		procSetTextColor.Call(hdc, rgb(31, 41, 55))
	case p.hStatus:
		switch p.statusKind {
		case 1:
			procSetTextColor.Call(hdc, rgb(22, 128, 62))
		case 2:
			procSetTextColor.Call(hdc, rgb(185, 28, 28))
		default:
			procSetTextColor.Call(hdc, rgb(75, 85, 99))
		}
	case p.hLocalURL:
		procSetTextColor.Call(hdc, rgb(29, 78, 216))
	case p.hLanURL:
		procSetTextColor.Call(hdc, rgb(15, 118, 110))
	case p.hDBInfo, p.hNetHint, p.hPerfHint:
		procSetTextColor.Call(hdc, rgb(75, 85, 99))
	case p.hStats:
		procSetTextColor.Call(hdc, rgb(55, 65, 81))
	default:
		procSetTextColor.Call(hdc, rgb(31, 41, 55))
	}
	return p.brushWhite
}

// ---------- 文本/控件辅助 ----------

func utf16Ptr(s string) *uint16 {
	p, _ := windows.UTF16PtrFromString(s)
	return p
}

func utf16WithNulls(s string) []uint16 {
	out := utf16.Encode([]rune(s))
	return append(out, 0)
}

func (p *panel) rawSetText(hwnd uintptr, s string) {
	t, _ := windows.UTF16PtrFromString(s)
	procSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(t)))
}

func (p *panel) setLabel(hwnd uintptr, s string) {
	if p.labelCache[hwnd] == s {
		return
	}
	p.labelCache[hwnd] = s
	p.rawSetText(hwnd, s)
}

func getText(hwnd uintptr) string {
	n, _, _ := procGetWindowTextLengthW.Call(hwnd)
	if n == 0 {
		return ""
	}
	buf := make([]uint16, n+2)
	procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), n+1)
	return windows.UTF16ToString(buf)
}

func isChecked(hwnd uintptr) bool {
	r, _, _ := procSendMessageW.Call(hwnd, bmGetCheck, 0, 0)
	return r == bstChecked
}

func setChecked(hwnd uintptr, on bool) {
	v := uintptr(0)
	if on {
		v = 1
	}
	procSendMessageW.Call(hwnd, bmSetCheck, v, 0)
}

func (p *panel) enable(hwnd uintptr, on bool) {
	if cur, ok := p.enabledCache[hwnd]; ok && cur == on {
		return
	}
	p.enabledCache[hwnd] = on
	v := uintptr(0)
	if on {
		v = 1
	}
	procEnableWindow.Call(hwnd, v)
}

func (p *panel) addCtrl(class, text string, style, exStyle uint32, x, y, w, h int, id int, font uintptr) uintptr {
	cls, _ := windows.UTF16PtrFromString(class)
	txt, _ := windows.UTF16PtrFromString(text)
	hwnd, _, _ := procCreateWindowExW.Call(
		uintptr(exStyle), uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(txt)),
		uintptr(style),
		uintptr(p.s(x)), uintptr(p.s(y)), uintptr(p.s(w)), uintptr(p.s(h)),
		p.hwnd, uintptr(id), p.hinst, 0,
	)
	if hwnd != 0 && font != 0 {
		procSendMessageW.Call(hwnd, wmSetFont, font, 1)
	}
	return hwnd
}

func (p *panel) newFont(px int, weight uintptr) uintptr {
	family, _ := windows.UTF16PtrFromString("Microsoft YaHei UI")
	f, _, _ := procCreateFontW.Call(
		uintptr(-p.s(px)), 0, 0, 0, weight,
		0, 0, 0, // italic, underline, strikeout
		1, // DEFAULT_CHARSET
		0, // OUT_DEFAULT_PRECIS
		0, // CLIP_DEFAULT_PRECIS
		5, // CLEARTYPE_QUALITY
		0, // DEFAULT_PITCH | FF_DONTCARE
		uintptr(unsafe.Pointer(family)),
	)
	if f != 0 {
		p.fonts = append(p.fonts, f)
	}
	return f
}

func (p *panel) newBrush(color uintptr) uintptr {
	b, _, _ := procCreateSolidBrush.Call(color)
	if b != 0 {
		p.brushes = append(p.brushes, b)
	}
	return b
}

// ---------- 布局 ----------

const (
	panelW = 900
	panelH = 690
)

func (p *panel) buildControls() {
	p.fTitle = p.newFont(22, 600)
	p.fSub = p.newFont(12, 400)
	p.fBody = p.newFont(13, 400)
	p.fBodyBold = p.newFont(13, 600)
	p.fStatus = p.newFont(18, 600)
	p.fSmall = p.newFont(12, 400)
	p.fButton = p.newFont(13, 400)
	p.fEdit = p.newFont(13, 400)
	p.fLog = p.newFont(12, 400)

	const (
		wEdit = wsChild | wsVisible | wsBorder | wsTabStop | esAutoHScroll
		wBtn  = wsChild | wsVisible | wsTabStop | bsPushButton
		wGrp  = wsChild | wsVisible | bsGroupBox | ssNoPrefix
		wLbl  = wsChild | wsVisible | ssLeftNoWrap | ssNoPrefix
		wLblW = wsChild | wsVisible | ssLeft | ssNoPrefix
	)

	// 头部
	p.hTitle = p.addCtrl("STATIC", "圣言 · 服务控制台", wLbl, 0, 24, 12, 600, 32, 0, p.fTitle)
	p.hSub = p.addCtrl("STATIC", "中文圣经研读 · 后端服务与局域网访问设置（研读界面将在默认浏览器中打开）", wLbl, 0, 24, 42, 760, 18, 0, p.fSub)

	// —— 服务状态 ——
	p.addCtrl("BUTTON", "服务状态", wGrp, 0, 20, 70, 860, 132, 0, p.fBodyBold)
	p.hStatus = p.addCtrl("STATIC", "● 服务已停止", wLbl, 0, 36, 92, 320, 28, 0, p.fStatus)

	p.hStart = p.addCtrl("BUTTON", "启动服务", wBtn, 0, 548, 88, 88, 30, idStart, p.fButton)
	p.hStop = p.addCtrl("BUTTON", "停止服务", wBtn, 0, 644, 88, 88, 30, idStop, p.fButton)
	p.hOpenBrowser = p.addCtrl("BUTTON", "打开研读界面", wBtn, 0, 740, 88, 124, 30, idOpenBrowser, p.fButton)

	p.addCtrl("STATIC", "本机访问", wLbl, 0, 36, 132, 64, 18, 0, p.fSmall)
	p.hLocalURL = p.addCtrl("STATIC", "—", wLbl, 0, 106, 131, 720, 20, 0, p.fEdit)

	p.addCtrl("STATIC", "局域网访问", wLbl, 0, 36, 156, 64, 18, 0, p.fSmall)
	p.hLanURL = p.addCtrl("STATIC", "—", wLbl, 0, 106, 155, 760, 20, 0, p.fEdit)

	p.hStats = p.addCtrl("STATIC", "—", wLbl, 0, 36, 178, 828, 18, 0, p.fSmall)

	// —— 数据库 ——
	p.addCtrl("BUTTON", "数据库", wGrp, 0, 20, 210, 860, 88, 0, p.fBodyBold)
	p.hDBPath = p.addCtrl("EDIT", "", wEdit, 0, 36, 230, 606, 26, 2001, p.fEdit)
	procSendMessageW.Call(p.hDBPath, emSetCue, 1, uintptr(unsafe.Pointer(utf16Ptr("留空则自动使用程序目录或当前目录下的 bible.db"))))
	p.hPickDB = p.addCtrl("BUTTON", "选择数据库…", wBtn, 0, 650, 229, 112, 28, idPickDB, p.fButton)
	p.hReloadDB = p.addCtrl("BUTTON", "重新载入", wBtn, 0, 770, 229, 94, 28, idReloadDB, p.fButton)
	p.hDBInfo = p.addCtrl("STATIC", "—", wLbl, 0, 36, 264, 828, 18, 0, p.fSmall)

	// —— 网络与访问 ——
	p.addCtrl("BUTTON", "网络与访问", wGrp, 0, 20, 306, 860, 118, 0, p.fBodyBold)
	p.hRadioLocal = p.addCtrl("BUTTON", "仅本机访问（127.0.0.1）", wsChild|wsVisible|wsTabStop|wsGroup|bsAutoRadio, 0, 36, 326, 208, 22, idRadioLocal, p.fBody)
	p.hRadioLAN = p.addCtrl("BUTTON", "允许局域网访问（0.0.0.0）", wsChild|wsVisible|wsTabStop|bsAutoRadio, 0, 252, 326, 226, 22, idRadioLAN, p.fBody)

	p.addCtrl("STATIC", "端口", wLbl, 0, 36, 360, 36, 20, 0, p.fBody)
	p.hPort = p.addCtrl("EDIT", "17890", wEdit|esAutoHScroll, 0, 76, 356, 70, 26, 2002, p.fEdit)
	p.addCtrl("STATIC", "（1–65535）", wLbl, 0, 152, 360, 92, 18, 0, p.fSmall)

	p.hAutoOpen = p.addCtrl("BUTTON", "启动后自动在浏览器打开研读界面", wsChild|wsVisible|wsTabStop|bsAutoCheckBox, 0, 252, 357, 300, 22, idAutoOpen, p.fBody)

	p.hNetHint = p.addCtrl("STATIC", "", wLbl, 0, 36, 392, 828, 18, 0, p.fSmall)

	// —— 性能 ——
	p.addCtrl("BUTTON", "性能", wGrp, 0, 20, 432, 860, 86, 0, p.fBodyBold)
	p.addCtrl("STATIC", "最大并发请求", wLbl, 0, 36, 457, 88, 20, 0, p.fBody)
	p.hMaxConc = p.addCtrl("EDIT", "64", wEdit, 0, 128, 453, 64, 26, 2003, p.fEdit)
	p.addCtrl("STATIC", "（1–512）", wLbl, 0, 198, 457, 76, 18, 0, p.fSmall)

	p.addCtrl("STATIC", "数据库连接池", wLbl, 0, 300, 457, 88, 20, 0, p.fBody)
	p.hPool = p.addCtrl("EDIT", "8", wEdit, 0, 392, 453, 56, 26, 2004, p.fEdit)
	p.addCtrl("STATIC", "（1–64）", wLbl, 0, 454, 457, 66, 18, 0, p.fSmall)

	p.hPerfHint = p.addCtrl("STATIC", "最大并发：同时处理的 API 请求上限，超出后排队等待并保护 SQLite；连接池：SQLite 可同时打开的连接数。", wLbl, 0, 36, 488, 828, 18, 0, p.fSmall)

	// —— 操作按钮 ——
	p.hBackup = p.addCtrl("BUTTON", "备份数据库", wBtn, 0, 452, 528, 100, 32, idBackup, p.fButton)
	p.hOpenDir = p.addCtrl("BUTTON", "打开数据目录", wBtn, 0, 560, 528, 100, 32, idOpenDir, p.fButton)
	p.hDefaults = p.addCtrl("BUTTON", "恢复默认", wBtn, 0, 668, 528, 92, 32, idDefaults, p.fButton)
	p.hApply = p.addCtrl("BUTTON", "应用设置", wBtn|bsDefPushButton, 0, 768, 528, 96, 32, idApply, p.fButton)

	// —— 运行日志 ——
	p.addCtrl("BUTTON", "运行日志", wGrp, 0, 20, 570, 860, 104, 0, p.fBodyBold)
	p.hLog = p.addCtrl("EDIT", "", wsChild|wsVisible|wsBorder|wsVScroll|wsTabStop|esMultiline|esReadOnly|esAutoVScroll, 0, 36, 590, 828, 72, 2005, p.fLog)
	procSendMessageW.Call(p.hLog, emSetReadOnly, 1, 0)
}

// ---------- 状态刷新 ----------

func formatUptime(sec int64) string {
	if sec < 0 {
		sec = 0
	}
	h := sec / 3600
	m := (sec % 3600) / 60
	s := sec % 60
	return fmt.Sprintf("%02d:%02d:%02d", h, m, s)
}

func thousands(n uint64) string {
	s := strconv.FormatUint(n, 10)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	pre := len(s) % 3
	if pre > 0 {
		b.WriteString(s[:pre])
		if len(s) > pre {
			b.WriteByte(',')
		}
	}
	for i := pre; i < len(s); i += 3 {
		b.WriteString(s[i : i+3])
		if i+3 < len(s) {
			b.WriteByte(',')
		}
	}
	return b.String()
}

func (p *panel) refresh() {
	st := p.ctrl.Status()

	// 状态行
	switch {
	case st.Running:
		p.statusKind = 1
		p.setLabel(p.hStatus, "● 服务运行中")
	case st.LastError != "":
		p.statusKind = 2
		p.setLabel(p.hStatus, "● 服务未运行（启动失败）")
	default:
		p.statusKind = 0
		p.setLabel(p.hStatus, "● 服务已停止")
	}

	p.enable(p.hStart, !st.Running)
	p.enable(p.hStop, st.Running)
	p.enable(p.hOpenBrowser, st.Running)
	p.enable(p.hBackup, st.Running)

	if st.Running {
		p.setLabel(p.hLocalURL, st.LocalURL)
		if len(st.LANURLs) > 0 {
			p.setLabel(p.hLanURL, strings.Join(st.LANURLs, "   "))
		} else if st.Host == ctrl.HostLAN {
			p.setLabel(p.hLanURL, "未检测到可用的局域网 IPv4 地址")
		} else {
			p.setLabel(p.hLanURL, "未开启（仅本机可访问）")
		}
		p.setLabel(p.hStats, fmt.Sprintf("并发 %d / %d   ·   等待 %d   ·   累计请求 %s   ·   等待放弃 %d   ·   数据库连接 %d / %d   ·   已运行 %s",
			st.Active, st.MaxConcurrent, st.Waiting, thousands(st.TotalRequests), st.RefusedRequests, st.DBConnsOpen, st.DBMaxConns, formatUptime(st.UptimeSeconds)))
	} else {
		p.setLabel(p.hLocalURL, "—")
		p.setLabel(p.hLanURL, "—")
		if st.LastError != "" {
			p.setLabel(p.hStats, "上次错误："+st.LastError)
		} else {
			p.setLabel(p.hStats, "服务未运行 · 点击「启动服务」后即可在浏览器中研读")
		}
	}

	// 数据库信息行
	switch {
	case st.Running:
		auto := ""
		if st.Config.DBPath == "" {
			auto = "自动定位："
		}
		p.setLabel(p.hDBInfo, fmt.Sprintf("%s%s   ·   %d 节经文   ·   %d 个译本   ·   %d 卷   ·   %s 条交叉引用   ·   %.1f MB",
			auto, st.DBPath, st.DBStats.CuvsVerses, st.DBStats.Translations, st.DBStats.Books, thousands(uint64(st.DBStats.CrossRefs)), float64(st.DBSize)/1048576))
	case st.DBPath != "":
		p.setLabel(p.hDBInfo, fmt.Sprintf("上次使用的数据库：%s   ·   服务未运行", st.DBPath))
	default:
		p.setLabel(p.hDBInfo, "尚未打开数据库")
	}

	// 日志增量
	p.drainLogs()
}

func (p *panel) drainLogs() {
	entries := p.ctrl.LogsSince(p.logSeq)
	if len(entries) == 0 {
		return
	}
	var b strings.Builder
	for _, e := range entries {
		if e.Seq > p.logSeq {
			p.logSeq = e.Seq
		}
		prefix := ""
		switch e.Level {
		case ctrl.LevelOK:
			prefix = "✓ "
		case ctrl.LevelWarn:
			prefix = "⚠ "
		case ctrl.LevelError:
			prefix = "✗ "
		}
		b.WriteString(e.Time)
		b.WriteString("  ")
		b.WriteString(prefix)
		b.WriteString(strings.ReplaceAll(e.Text, "\n", " "))
		b.WriteString("\r\n")
	}
	text := b.String()
	p.appendLogText(text)
}

func (p *panel) appendLogText(text string) {
	p.logBuf = append(p.logBuf, text)
	p.logChars += len(text)
	if p.logChars > 48000 {
		// 仅保留最近的若干行，避免编辑框内容无限增长
		all := strings.Join(p.logBuf, "")
		lines := strings.Split(strings.TrimRight(all, "\r\n"), "\r\n")
		if len(lines) > 140 {
			lines = lines[len(lines)-140:]
		}
		all = strings.Join(lines, "\r\n") + "\r\n"
		p.logBuf = []string{all}
		p.logChars = len(all)
		procSendMessageW.Call(p.hLog, emSetReadOnly, 0, 0)
		p.rawSetText(p.hLog, all)
		procSendMessageW.Call(p.hLog, emSetReadOnly, 1, 0)
		n, _, _ := procSendMessageW.Call(p.hLog, wmGetTextLength, 0, 0)
		procSendMessageW.Call(p.hLog, emSetSel, n, n)
		procSendMessageW.Call(p.hLog, emScrollCaret, 0, 0)
		return
	}
	procSendMessageW.Call(p.hLog, emSetReadOnly, 0, 0)
	n, _, _ := procSendMessageW.Call(p.hLog, wmGetTextLength, 0, 0)
	procSendMessageW.Call(p.hLog, emSetSel, n, n)
	u := utf16Ptr(text)
	procSendMessageW.Call(p.hLog, emReplaceSel, 0, uintptr(unsafe.Pointer(u)))
	procSendMessageW.Call(p.hLog, emScrollCaret, 0, 0)
	procSendMessageW.Call(p.hLog, emSetReadOnly, 1, 0)
}

// ---------- 表单 ----------

func (p *panel) updateNetHint(lan bool) {
	if lan {
		p.setLabel(p.hNetHint, "开启后，同一局域网内的其他设备可用上方「局域网访问」地址打开研读界面并写入笔记；请仅在可信网络中使用，并在防火墙中允许本程序。")
	} else {
		p.setLabel(p.hNetHint, "仅本机可访问：只有这台电脑能打开研读界面。如需让手机、平板或其他电脑访问，请选择「允许局域网访问」。")
	}
}

func (p *panel) fillForm(cfg ctrl.Config, dbPath string) {
	p.rawSetText(p.hDBPath, dbPath)
	p.rawSetText(p.hPort, strconv.Itoa(cfg.Port))
	p.rawSetText(p.hMaxConc, strconv.Itoa(cfg.MaxConcurrent))
	p.rawSetText(p.hPool, strconv.Itoa(cfg.DBMaxConns))
	setChecked(p.hAutoOpen, cfg.AutoOpenBrowser)
	lan := cfg.Host == ctrl.HostLAN || (cfg.Host != ctrl.HostLocal && cfg.Host != "")
	setChecked(p.hRadioLocal, !lan)
	setChecked(p.hRadioLAN, lan)
	p.updateNetHint(lan)
}

func (p *panel) syncForm() {
	cfg := p.ctrl.Config()
	p.fillForm(cfg, cfg.DBPath)
}

func (p *panel) readForm() (ctrl.Config, error) {
	cfg := ctrl.Config{
		DBPath:          strings.TrimSpace(getText(p.hDBPath)),
		Host:            ctrl.HostLocal,
		AutoOpenBrowser: isChecked(p.hAutoOpen),
	}
	if isChecked(p.hRadioLAN) {
		cfg.Host = ctrl.HostLAN
	}
	portStr := strings.TrimSpace(getText(p.hPort))
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		procSetFocus.Call(p.hPort)
		return cfg, fmt.Errorf("端口号「%s」无效，请填写 1–65535 之间的整数", portStr)
	}
	cfg.Port = port
	mcStr := strings.TrimSpace(getText(p.hMaxConc))
	mc, err := strconv.Atoi(mcStr)
	if err != nil || mc < ctrl.MinMaxConcurrent || mc > ctrl.MaxMaxConcurrent {
		procSetFocus.Call(p.hMaxConc)
		return cfg, fmt.Errorf("最大并发请求数「%s」无效，请填写 %d–%d 之间的整数", mcStr, ctrl.MinMaxConcurrent, ctrl.MaxMaxConcurrent)
	}
	cfg.MaxConcurrent = mc
	poolStr := strings.TrimSpace(getText(p.hPool))
	pool, err := strconv.Atoi(poolStr)
	if err != nil || pool < ctrl.MinDBMaxConns || pool > ctrl.MaxDBMaxConns {
		procSetFocus.Call(p.hPool)
		return cfg, fmt.Errorf("数据库连接池「%s」无效，请填写 %d–%d 之间的整数", poolStr, ctrl.MinDBMaxConns, ctrl.MaxDBMaxConns)
	}
	cfg.DBMaxConns = pool
	return cfg, nil
}

func (p *panel) waitCursor() func() {
	cur, _, _ := procLoadCursorW.Call(0, 32514) // IDC_WAIT
	old, _, _ := procSetCursor.Call(cur)
	return func() {
		procSetCursor.Call(old)
	}
}

// ---------- 命令处理 ----------

func (p *panel) onCommand(id, code int) bool {
	if code != bnClicked && id != idOK && id != idCancel {
		// 单选框/复选框的 BN_CLICKED 同为 0；编辑框通知（EN_CHANGE 等）忽略
		if code >= 0x0300 && code <= 0x0302 { // EN_CHANGE / EN_UPDATE / EN_KILLFOCUS
			return false
		}
	}
	switch id {
	case idStart:
		p.doStart()
		return true
	case idStop:
		restore := p.waitCursor()
		p.ctrl.Stop()
		restore()
		p.refresh()
		return true
	case idOpenBrowser:
		p.doOpenBrowser()
		return true
	case idPickDB:
		p.doPickDB()
		return true
	case idReloadDB:
		p.doReloadDB()
		return true
	case idApply, idOK:
		p.doApply()
		return true
	case idDefaults:
		p.doDefaults()
		return true
	case idBackup:
		p.doBackup()
		return true
	case idOpenDir:
		p.doOpenDir()
		return true
	case idRadioLocal, idRadioLAN:
		p.updateNetHint(isChecked(p.hRadioLAN))
		return true
	case idAutoOpen:
		return true
	case idCancel:
		procPostMessageW.Call(p.hwnd, wmClose, 0, 0)
		return true
	}
	return false
}

func (p *panel) doStart() {
	restore := p.waitCursor()
	err := p.ctrl.Start()
	restore()
	if err != nil {
		p.refresh()
		p.errorBox("无法启动服务", err.Error())
		return
	}
	if p.ctrl.ShouldAutoOpenBrowser() {
		if url := p.ctrl.Status().LocalURL; url != "" {
			if oerr := OpenInBrowser(url); oerr != nil {
				p.ctrl.Logf(ctrl.LevelWarn, "自动打开浏览器失败：%v（可点击「打开研读界面」重试）", oerr)
			} else {
				p.ctrl.Logf(ctrl.LevelInfo, "已在默认浏览器中打开研读界面：%s", url)
			}
		}
	}
	p.syncForm()
	p.refresh()
}

func (p *panel) doOpenBrowser() {
	st := p.ctrl.Status()
	if !st.Running || st.LocalURL == "" {
		p.errorBox("服务未运行", "请先点击「启动服务」，再打开研读界面。")
		return
	}
	if err := OpenInBrowser(st.LocalURL); err != nil {
		p.errorBox("无法打开浏览器", "请在浏览器中手动访问：\n"+st.LocalURL+"\n\n错误信息："+err.Error())
	}
}

func (p *panel) doPickDB() {
	initial := strings.TrimSpace(getText(p.hDBPath))
	if initial == "" {
		initial = p.ctrl.Status().DBPath
	}
	chosen, ok := p.pickFile(initial)
	if !ok {
		return
	}
	p.rawSetText(p.hDBPath, chosen)
	p.applyForm()
}

func (p *panel) doReloadDB() {
	cfg, err := p.readForm()
	if err != nil {
		p.errorBox("设置无效", err.Error())
		return
	}
	cur := p.ctrl.Config()
	sameDB := strings.EqualFold(strings.TrimSpace(cfg.DBPath), strings.TrimSpace(cur.DBPath))
	sameOthers := cfg.Host == cur.Host && cfg.Port == cur.Port && cfg.MaxConcurrent == cur.MaxConcurrent &&
		cfg.DBMaxConns == cur.DBMaxConns && cfg.AutoOpenBrowser == cur.AutoOpenBrowser
	restore := p.waitCursor()
	defer restore()
	if sameDB && sameOthers {
		if err := p.ctrl.Reopen(); err != nil {
			p.refresh()
			p.errorBox("重新载入数据库失败", err.Error())
			return
		}
		p.ctrl.Logf(ctrl.LevelOK, "数据库已重新载入")
		p.refresh()
		return
	}
	if err := p.ctrl.Apply(cfg); err != nil {
		p.syncForm()
		p.refresh()
		p.errorBox("重新载入数据库失败", err.Error())
		return
	}
	p.syncForm()
	p.refresh()
}

func (p *panel) applyForm() {
	cfg, err := p.readForm()
	if err != nil {
		p.errorBox("设置无效", err.Error())
		return
	}
	restore := p.waitCursor()
	err = p.ctrl.Apply(cfg)
	restore()
	if err != nil {
		p.syncForm()
		p.refresh()
		p.errorBox("应用设置失败", err.Error()+"\n\n已自动恢复为之前的有效设置。")
		return
	}
	p.syncForm()
	p.refresh()
}

func (p *panel) doApply() {
	before := p.ctrl.Config()
	after := before
	p.applyForm()
	after = p.ctrl.Config()
	// 若正在运行且新配置需要重启，询问是否打开浏览器（仅当自动打开开启且服务刚被重启）
	if !beforeEqual(before, after) && p.ctrl.ShouldAutoOpenBrowser() && p.ctrl.Running() && (before.Host != after.Host || before.Port != after.Port || before.DBPath != after.DBPath) {
		if url := p.ctrl.Status().LocalURL; url != "" {
			if err := OpenInBrowser(url); err == nil {
				p.ctrl.Logf(ctrl.LevelInfo, "已在默认浏览器中打开研读界面：%s", url)
				p.refresh()
			}
		}
	}
}

func beforeEqual(a, b ctrl.Config) bool {
	return a.DBPath == b.DBPath && a.Host == b.Host && a.Port == b.Port && a.AutoOpenBrowser == b.AutoOpenBrowser &&
		a.MaxConcurrent == b.MaxConcurrent && a.DBMaxConns == b.DBMaxConns
}

func (p *panel) doDefaults() {
	def := ctrl.DefaultConfig()
	// 保留当前填写的数据库路径，避免误丢用户选择的数据库
	def.DBPath = strings.TrimSpace(getText(p.hDBPath))
	p.fillForm(def, def.DBPath)
	p.ctrl.Logf(ctrl.LevelInfo, "已填入默认设置（仅本机 127.0.0.1 · 端口 17890 · 并发 64 · 连接池 8）")
	p.applyForm()
}

func (p *panel) doBackup() {
	if !p.ctrl.Running() {
		p.errorBox("服务未运行", "请先启动服务，再备份数据库。")
		return
	}
	restore := p.waitCursor()
	res, err := p.ctrl.Backup()
	restore()
	p.refresh()
	if err != nil {
		p.errorBox("备份失败", err.Error())
		return
	}
	p.infoBox("备份完成", fmt.Sprintf("已生成一致性快照：\n\n%s\n\n文件大小：%.1f MB\n用时：%.2f 秒", res.Path, float64(res.Size)/1048576, res.ElapsedMS/1000))
}

func (p *panel) doOpenDir() {
	target := p.ctrl.Status().DBPath
	if target == "" {
		target = strings.TrimSpace(getText(p.hDBPath))
	}
	if target == "" {
		p.errorBox("无法打开目录", "尚未确定数据库位置，请先选择数据库或启动服务。")
		return
	}
	if err := OpenFolder(target); err != nil {
		p.errorBox("无法打开目录", err.Error())
	}
}

// ---------- 文件对话框与消息框 ----------

const (
	ofnReadOnly      = 0x00000001
	ofnHideReadOnly  = 0x00000004
	ofnNoChangeDir   = 0x00000008
	ofnPathMustExist = 0x00000800
	ofnFileMustExist = 0x00001000
	ofnExplorer      = 0x00080000
	ofnEnableHook    = 0x00000020
)

func (p *panel) pickFile(initial string) (string, bool) {
	buf := make([]uint16, 4096)
	if initial != "" {
		enc := utf16.Encode([]rune(initial))
		if len(enc) < len(buf)-2 {
			copy(buf, enc)
		}
	}
	filter := utf16WithNulls("SQLite 数据库 (*.db;*.sqlite;*.sqlite3)\x00*.db;*.sqlite;*.sqlite3\x00所有文件 (*.*)\x00*.*\x00")
	title := utf16Ptr("选择圣经数据库文件（bible.db）")
	defExt := utf16Ptr("db")
	var initialDir *uint16
	if idx := strings.LastIndexAny(initial, `\/`); idx > 0 {
		initialDir = utf16Ptr(initial[:idx])
	}
	ofn := openFileName{
		lStructSize:     uint32(unsafe.Sizeof(openFileName{})),
		hwndOwner:       p.hwnd,
		lpstrFilter:     &filter[0],
		nFilterIndex:    1,
		lpstrFile:       &buf[0],
		nMaxFile:        uint32(len(buf)),
		lpstrInitialDir: initialDir,
		lpstrTitle:      title,
		flags:           ofnExplorer | ofnFileMustExist | ofnPathMustExist | ofnHideReadOnly | ofnNoChangeDir,
		lpstrDefExt:     defExt,
	}
	r, _, _ := procGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	if r == 0 {
		return "", false
	}
	return windows.UTF16ToString(buf), true
}

func showMessageBox(owner uintptr, title, text string, flags uint32) {
	t, _ := windows.UTF16PtrFromString(title)
	m, _ := windows.UTF16PtrFromString(text)
	procMessageBoxW.Call(owner, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), uintptr(flags))
}

func (p *panel) errorBox(title, text string) {
	showMessageBox(p.hwnd, title, text, mbOK|mbIconError)
}

func (p *panel) infoBox(title, text string) {
	showMessageBox(p.hwnd, title, text, mbOK|mbIconInfo)
}

// ShowError 弹出原生错误消息框。
func ShowError(title, text string) { showMessageBox(0, title, text, mbOK|mbIconError) }

// ShowInfo 弹出原生提示消息框。
func ShowInfo(title, text string) { showMessageBox(0, title, text, mbOK|mbIconInfo) }

// ---------- 启动 ----------

func screenDPI() float64 {
	hdc, _, _ := procGetDC.Call(0)
	if hdc == 0 {
		return 96
	}
	dpi, _, _ := procGetDeviceCaps.Call(hdc, 88) // LOGPIXELSX
	procReleaseDC.Call(0, hdc)
	if dpi == 0 {
		return 96
	}
	return float64(dpi)
}

func workArea() rect {
	var wa rect
	r, _, _ := procSystemParametersInfoW.Call(0x0030, 0, uintptr(unsafe.Pointer(&wa)), 0)
	if r == 0 || wa.Right <= wa.Left || wa.Bottom <= wa.Top {
		w, _, _ := procGetSystemMetrics.Call(0)
		h, _, _ := procGetSystemMetrics.Call(1)
		return rect{0, 0, int32(w), int32(h)}
	}
	return wa
}

// RunPanel 创建并显示服务控制台窗口，进入消息循环直到窗口关闭。
func RunPanel(opts PanelOptions) error {
	if opts.Controller == nil {
		return errors.New("缺少服务控制器")
	}
	if opts.Title == "" {
		opts.Title = "圣言 · 服务控制台"
	}
	if opts.IconID == 0 {
		opts.IconID = 1
	}
	ctrlr := opts.Controller

	scale := screenDPI() / 96.0
	if scale < 1 {
		scale = 1
	}
	wa := workArea()
	waW := float64(wa.Right - wa.Left)
	waH := float64(wa.Bottom - wa.Top)

	// 依据工作区大小限制缩放，保证整窗可见
	const style = wsOverlapped | wsCaption | wsSysMenu | wsMinimizeBox | wsClipChild | wsClipSibling
	const exStyle = wsExAppWindow
	for i := 0; i < 4; i++ {
		var rc rect
		rc.Right = int32(float64(panelW) * scale)
		rc.Bottom = int32(float64(panelH) * scale)
		procAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(&rc)), style, 0, exStyle)
		ww := float64(rc.Right - rc.Left)
		wh := float64(rc.Bottom - rc.Top)
		if ww <= waW-16 && wh <= waH-16 {
			break
		}
		f := (waW - 16) / ww
		if f2 := (waH - 16) / wh; f2 < f {
			f = f2
		}
		if f >= 0.95 {
			break
		}
		scale *= f
		if scale < 0.75 {
			scale = 0.75
			break
		}
	}

	p := &panel{
		ctrl: ctrlr, scale: scale, labelCache: map[uintptr]string{}, enabledCache: map[uintptr]bool{},
	}
	p.brushBG, _, _ = procGetSysColorBrush.Call(15) // COLOR_BTNFACE
	if p.brushBG == 0 {
		p.brushBG = p.newBrush(rgb(240, 240, 240))
	}
	p.brushWhite = p.newBrush(rgb(255, 255, 255))
	p.brushAccent = p.newBrush(rgb(196, 160, 96))
	p.brushHollow, _, _ = procGetStockObject.Call(5) // NULL_BRUSH / HOLLOW_BRUSH

	p.hinst, _, _ = procGetModuleHandleW.Call(0)

	className := utf16Ptr("ShengyanControlPanel")
	cursor, _, _ := procLoadCursorW.Call(0, 32512) // IDC_ARROW
	icon, _, _ := procLoadIconW.Call(p.hinst, uintptr(opts.IconID))

	wc := wndClassEx{
		style:         0x0003, // CS_VREDRAW | CS_HREDRAW
		lpfnWndProc:   wndProcCallback,
		hInstance:     p.hinst,
		hIcon:         icon,
		hCursor:       cursor,
		hbrBackground: 16, // COLOR_BTNFACE + 1
		lpszClassName: className,
		hIconSm:       icon,
	}
	wc.cbSize = uint32(unsafe.Sizeof(wc))
	atom, _, regErr := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	if atom == 0 {
		// 1410 = ERROR_CLASS_ALREADY_EXISTS
		if errno, ok := regErr.(syscall.Errno); !ok || errno != 1410 {
			return fmt.Errorf("注册窗口类失败：%v", regErr)
		}
	}

	var rc rect
	rc.Right = int32(float64(panelW) * scale)
	rc.Bottom = int32(float64(panelH) * scale)
	procAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(&rc)), style, 0, exStyle)
	ww := int(rc.Right - rc.Left)
	wh := int(rc.Bottom - rc.Top)
	x := int(wa.Left) + (int(wa.Right-wa.Left)-ww)/2
	y := int(wa.Top) + (int(wa.Bottom-wa.Top)-wh)/2
	if x < int(wa.Left) {
		x = int(wa.Left)
	}
	if y < int(wa.Top) {
		y = int(wa.Top)
	}

	titlePtr := utf16Ptr(opts.Title)
	hwnd, _, createErr := procCreateWindowExW.Call(
		exStyle, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(titlePtr)),
		style, uintptr(x), uintptr(y), uintptr(ww), uintptr(wh),
		0, 0, p.hinst, 0,
	)
	if hwnd == 0 {
		return fmt.Errorf("创建控制台窗口失败：%v", createErr)
	}
	p.hwnd = hwnd
	activePanels.Store(hwnd, p)

	p.buildControls()
	p.syncForm()
	p.refresh()

	procSetTimer.Call(hwnd, timerRefresh, 500, 0)
	procShowWindow.Call(hwnd, swShow)
	procUpdateWindow.Call(hwnd)
	procSetForegroundWindow.Call(hwnd)
	if p.hStart != 0 && !ctrlr.Running() {
		procSetFocus.Call(p.hStart)
	}

	var m winMsg
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		if isDlg, _, _ := procIsDialogMessageW.Call(hwnd, uintptr(unsafe.Pointer(&m))); isDlg != 0 {
			continue
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}

	// 清理 GDI 对象
	for _, f := range p.fonts {
		procDeleteObject.Call(f)
	}
	for _, b := range p.brushes {
		procDeleteObject.Call(b)
	}
	procUnregisterClassW.Call(uintptr(unsafe.Pointer(className)), p.hinst)
	return nil
}

// OpenInBrowser 使用系统默认浏览器打开链接。
func OpenInBrowser(url string) error {
	// 通过 cmd 的 start 命令确保使用默认浏览器，且不阻塞当前进程
	cmd := exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", url)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动默认浏览器失败：%w", err)
	}
	return nil
}

// OpenFolder 在资源管理器中定位文件（选中该文件）。
func OpenFolder(path string) error {
	cmd := exec.Command("explorer.exe", "/select,"+path)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("打开资源管理器失败：%w", err)
	}
	return nil
}
