package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/lafontaj/carddav-for-proton/i18n"
)

// Windows loads OpenGL before the program starts, from the program's
// folder if it holds an opengl32.dll, from the system's otherwise. Mesa,
// which draws in software, cannot be chosen once the program runs, and
// it must not sit next to the program: it would replace the driver of
// the graphics card on every computer that has one.
//
// So Mesa is kept in the mesa folder next to the program. The window
// first asks the system's OpenGL for its version. When it is older than
// 2.1, it starts itself again from the mesa folder, where Windows then
// finds Mesa, through a link to its own file made there (a second name
// for the same file, which costs no room), or a copy where a link is
// refused. Mesa is told to draw in software: its other way, through
// DirectX 12, fails in virtual machines.

const (
	// mesaFolder is the folder of Mesa, next to the program.
	mesaFolder = "mesa"
	// mesaMark tells the program it was started from the mesa folder.
	mesaMark = "CARDDAV_FOR_PROTON_MESA"
)

// mesaFiles are the files of Mesa the window needs.
var mesaFiles = []string{"opengl32.dll", "libgallium_wgl.dll"}

// fromMesa tells whether this program was started from the mesa folder.
func fromMesa() bool { return os.Getenv(mesaMark) == "1" }

// programDir is the folder of the program, the same whether it runs from
// there or from its mesa folder.
func programDir(self string) string {
	dir := filepath.Dir(self)
	if fromMesa() {
		dir = filepath.Dir(dir)
	}
	return dir
}

// prepareGraphics makes sure the window can draw. It returns false when
// this program must stop: another start of it, from the mesa folder,
// takes over, or the window cannot open at all, which the user is told.
func prepareGraphics() bool {
	if fromMesa() {
		return true
	}
	if v, err := systemOpenGL(); err == nil && openGLAtLeast(v, 2, 1) {
		return true
	}
	self, err := os.Executable()
	if err != nil {
		return true
	}
	mesa := filepath.Join(filepath.Dir(self), mesaFolder)
	if _, err := os.Stat(mesa); err != nil {
		tellNoWindow(i18n.T("The window cannot open: Windows offers it no OpenGL 2.1, which it needs to draw itself, as happens in virtual machines and over remote desktop. The mesa folder delivered with the program provides it: put it back next to the program, then open the window again. The service does not need OpenGL and is not affected."))
		return false
	}
	if err := startFromMesa(self, mesa); err != nil {
		tellNoWindow(i18n.T("The window cannot open: Windows offers it no OpenGL 2.1, and the mesa folder next to the program could not be used: %v", err))
	}
	return false
}

// startFromMesa starts this program again from the mesa folder, with the
// same arguments.
func startFromMesa(self, mesa string) error {
	for _, name := range mesaFiles {
		if _, err := os.Stat(filepath.Join(mesa, name)); err != nil {
			return err
		}
	}
	twin := filepath.Join(mesa, filepath.Base(self))
	if err := placeTwin(self, twin); err != nil {
		return err
	}
	cmd := exec.Command(twin, os.Args[1:]...)
	cmd.Env = append(os.Environ(), mesaMark+"=1")
	if os.Getenv("GALLIUM_DRIVER") == "" {
		cmd.Env = append(cmd.Env, "GALLIUM_DRIVER=llvmpipe")
	}
	return cmd.Start()
}

// placeTwin makes twin the same program as self: a link to it, or a copy
// where links are refused. A twin left by an older version is replaced.
func placeTwin(self, twin string) error {
	a, err := os.Stat(self)
	if err != nil {
		return err
	}
	if b, err := os.Stat(twin); err == nil {
		if os.SameFile(a, b) || (b.Size() == a.Size() && b.ModTime().Equal(a.ModTime())) {
			return nil
		}
		// A twin that runs cannot be removed, but can be set aside.
		if err := os.Remove(twin); err != nil {
			if err := os.Rename(twin, fmt.Sprintf("%s.%d.old", twin, time.Now().UnixNano())); err != nil {
				return err
			}
		}
	}
	if err := os.Link(self, twin); err == nil {
		return nil
	}
	return copyProgram(self, twin, a)
}

// copyProgram copies self to twin, with the same modification time, by
// which a later start recognises it.
func copyProgram(self, twin string, info os.FileInfo) error {
	in, err := os.Open(self)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := twin + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Chtimes(tmp, info.ModTime(), info.ModTime()); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, twin)
}

// tellNoWindow says, in a box of Windows, why the window does not open.
func tellNoWindow(text string) {
	title, _ := windows.UTF16PtrFromString(i18n.T("Proton contacts for Thunderbird"))
	body, _ := windows.UTF16PtrFromString(text)
	const iconError = 0x10
	_, _ = windows.MessageBox(0, body, title, iconError)
}

// The functions of Windows that the check of OpenGL calls. opengl32.dll is
// the system's: Windows loaded it at the start of the program.
var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	opengl32 = windows.NewLazySystemDLL("opengl32.dll")

	procCreateWindowExW   = user32.NewProc("CreateWindowExW")
	procDestroyWindow     = user32.NewProc("DestroyWindow")
	procGetDC             = user32.NewProc("GetDC")
	procReleaseDC         = user32.NewProc("ReleaseDC")
	procChoosePixelFormat = gdi32.NewProc("ChoosePixelFormat")
	procSetPixelFormat    = gdi32.NewProc("SetPixelFormat")
	procWglCreateContext  = opengl32.NewProc("wglCreateContext")
	procWglMakeCurrent    = opengl32.NewProc("wglMakeCurrent")
	procWglDeleteContext  = opengl32.NewProc("wglDeleteContext")
	procGlGetString       = opengl32.NewProc("glGetString")
)

// pixelFormatDescriptor is Windows' PIXELFORMATDESCRIPTOR.
type pixelFormatDescriptor struct {
	Size, Version                                                 uint16
	Flags                                                         uint32
	PixelType, ColorBits                                          byte
	RedBits, RedShift, GreenBits, GreenShift, BlueBits, BlueShift byte
	AlphaBits, AlphaShift                                         byte
	AccumBits, AccumRedBits, AccumGreenBits, AccumBlueBits        byte
	AccumAlphaBits, DepthBits, StencilBits, AuxBuffers, LayerType byte
	Reserved                                                      byte
	LayerMask, VisibleMask, DamageMask                            uint32
}

// systemOpenGL returns the version of OpenGL the system offers, as
// OpenGL words it: it opens an invisible window and asks.
func systemOpenGL() (string, error) {
	class, _ := windows.UTF16PtrFromString("STATIC")
	hwnd, _, _ := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 1, 1, 0, 0, 0, 0)
	if hwnd == 0 {
		return "", errors.New("no window")
	}
	defer procDestroyWindow.Call(hwnd)
	dc, _, _ := procGetDC.Call(hwnd)
	if dc == 0 {
		return "", errors.New("no device context")
	}
	defer procReleaseDC.Call(hwnd, dc)

	const (
		drawToWindow   = 0x04
		supportOpenGL  = 0x20
		doubleBuffered = 0x01
	)
	pfd := pixelFormatDescriptor{Version: 1, Flags: drawToWindow | supportOpenGL | doubleBuffered,
		ColorBits: 32, DepthBits: 24, StencilBits: 8}
	pfd.Size = uint16(unsafe.Sizeof(pfd))
	format, _, _ := procChoosePixelFormat.Call(dc, uintptr(unsafe.Pointer(&pfd)))
	if format == 0 {
		return "", errors.New("no pixel format")
	}
	if ok, _, _ := procSetPixelFormat.Call(dc, format, uintptr(unsafe.Pointer(&pfd))); ok == 0 {
		return "", errors.New("pixel format refused")
	}
	ctx, _, _ := procWglCreateContext.Call(dc)
	if ctx == 0 {
		return "", errors.New("no OpenGL context")
	}
	defer procWglDeleteContext.Call(ctx)
	if ok, _, _ := procWglMakeCurrent.Call(dc, ctx); ok == 0 {
		return "", errors.New("OpenGL context refused")
	}
	defer procWglMakeCurrent.Call(0, 0)

	const glVersion = 0x1F02
	p, _, _ := procGlGetString.Call(glVersion)
	if p == 0 {
		return "", errors.New("no version")
	}
	// The address comes from Windows, out of reach of Go's memory: read
	// it as such.
	return windows.BytePtrToString(*(**byte)(unsafe.Pointer(&p))), nil
}
