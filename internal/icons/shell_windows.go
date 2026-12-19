//go:build windows

package icons

import (
	"errors"
	"fmt"
	"image"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shell32 = windows.NewLazySystemDLL("shell32.dll")
	user32  = windows.NewLazySystemDLL("user32.dll")
	gdi32   = windows.NewLazySystemDLL("gdi32.dll")

	procSHCreateItemFromParsingName = shell32.NewProc("SHCreateItemFromParsingName")
	procGetDC                       = user32.NewProc("GetDC")
	procReleaseDC                   = user32.NewProc("ReleaseDC")
	procDeleteObject                = gdi32.NewProc("DeleteObject")
	procGetObjectW                  = gdi32.NewProc("GetObjectW")
	procGetDIBits                   = gdi32.NewProc("GetDIBits")
)

const (
	dibRGBColors = 0

	siigbfBiggerSizeOk = 0x0001
	siigbfIconOnly     = 0x0004

	coinitMultithreaded = 0x0
)

type guid struct {
	data1 uint32
	data2 uint16
	data3 uint16
	data4 [8]byte
}

// IShellItemImageFactory {bcc18b79-ba16-442f-80c4-8a59c30c463b}
var iidShellItemImageFactory = guid{
	data1: 0xbcc18b79,
	data2: 0xba16,
	data3: 0x442f,
	data4: [8]byte{0x80, 0xc4, 0x8a, 0x59, 0xc3, 0x0c, 0x46, 0x3b},
}

type bitmap struct {
	bmType       int32
	bmWidth      int32
	bmHeight     int32
	bmWidthBytes int32
	bmPlanes     uint16
	bmBitsPixel  uint16
	bmBits       uintptr
}

type bitmapInfoHeader struct {
	biSize          uint32
	biWidth         int32
	biHeight        int32
	biPlanes        uint16
	biBitCount      uint16
	biCompression   uint32
	biSizeImage     uint32
	biXPelsPerMeter int32
	biYPelsPerMeter int32
	biClrUsed       uint32
	biClrImportant  uint32
}

// shellIcon получает крупную иконку файла или папки через
// IShellItemImageFactory::GetImage. Если оболочка не смогла дать картинку,
// элемент остаётся с заглушкой-буквой (см. Dock.onIconLoaded).
func shellIcon(path string) (image.Image, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if err := windows.CoInitializeEx(0, coinitMultithreaded); err == nil || err == syscall.Errno(1) {
		defer windows.CoUninitialize()
	}

	pathPtr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}

	var factory unsafe.Pointer
	hr, _, _ := procSHCreateItemFromParsingName.Call(
		uintptr(unsafe.Pointer(pathPtr)),
		0,
		uintptr(unsafe.Pointer(&iidShellItemImageFactory)),
		uintptr(unsafe.Pointer(&factory)),
	)
	if int32(hr) < 0 || factory == nil {
		return nil, hresultError("SHCreateItemFromParsingName", hr)
	}
	defer comRelease(factory)

	// vtable: IUnknown (QueryInterface, AddRef, Release), затем GetImage.
	vtable := *(*unsafe.Pointer)(factory)
	getImage := (*[4]uintptr)(vtable)[3]

	// SIZE = {LONG cx, LONG cy}; на amd64 8-байтовая структура передаётся
	// в одном регистре.
	const wantSize = 256
	sizeArg := uintptr(wantSize) | uintptr(wantSize)<<32
	flags := uintptr(siigbfIconOnly | siigbfBiggerSizeOk)
	var hbm uintptr
	hr, _, _ = syscall.SyscallN(
		getImage,
		uintptr(factory),
		sizeArg,
		flags,
		uintptr(unsafe.Pointer(&hbm)),
	)
	if int32(hr) < 0 || hbm == 0 {
		if hbm != 0 {
			procDeleteObject.Call(hbm)
		}
		return nil, hresultError("IShellItemImageFactory.GetImage", hr)
	}
	defer procDeleteObject.Call(hbm)
	return hbitmapToImage(hbm)
}

func comRelease(obj unsafe.Pointer) {
	if obj == nil {
		return
	}
	vtable := *(*unsafe.Pointer)(obj)
	release := (*[3]uintptr)(vtable)[2]
	syscall.SyscallN(release, uintptr(obj))
}

func hresultError(where string, hr uintptr) error {
	if int32(hr) < 0 {
		return fmt.Errorf("%s: HRESULT 0x%08X", where, uint32(hr))
	}
	return fmt.Errorf("%s: пустой результат", where)
}

func hbitmapToImage(hbm uintptr) (image.Image, error) {
	var bm bitmap
	r1, _, err := procGetObjectW.Call(hbm, unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm)))
	if r1 == 0 || bm.bmWidth <= 0 || bm.bmHeight <= 0 {
		return nil, fmt.Errorf("GetObjectW: %w", err)
	}
	w, h := int(bm.bmWidth), int(bm.bmHeight)

	hdc, _, _ := procGetDC.Call(0)
	if hdc == 0 {
		return nil, errors.New("GetDC вернул 0")
	}
	defer procReleaseDC.Call(0, hdc)

	bi := bitmapInfoHeader{
		biSize:     uint32(unsafe.Sizeof(bitmapInfoHeader{})),
		biWidth:    int32(w),
		biHeight:   -int32(h),
		biPlanes:   1,
		biBitCount: 32,
	}
	buf := make([]byte, w*h*4)
	r1, _, err = procGetDIBits.Call(
		hdc,
		hbm,
		0,
		uintptr(h),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&bi)),
		dibRGBColors,
	)
	if r1 == 0 {
		return nil, fmt.Errorf("GetDIBits: %w", err)
	}
	return bgraToNRGBA(buf, w, h)
}

func bgraToNRGBA(buf []byte, w, h int) (image.Image, error) {
	anyAlpha := false
	for i := 3; i < len(buf); i += 4 {
		if buf[i] != 0 {
			anyAlpha = true
			break
		}
	}
	if !anyAlpha {
		return nil, errors.New("в HBITMAP нет альфа-канала")
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	copy(img.Pix, buf)
	for i := 0; i+3 < len(img.Pix); i += 4 {
		b, g, r, a := img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3]
		if a != 0 && a != 255 {
			// HBITMAP из shell обычно premultiplied.
			img.Pix[i] = uint8(min(255, int(r)*255/int(a)))
			img.Pix[i+1] = uint8(min(255, int(g)*255/int(a)))
			img.Pix[i+2] = uint8(min(255, int(b)*255/int(a)))
		} else {
			img.Pix[i], img.Pix[i+1], img.Pix[i+2] = r, g, b
		}
		img.Pix[i+3] = a
	}
	return cropOpaque(img), nil
}

// cropOpaque обрезает прозрачные поля вокруг значка: оболочка может вернуть
// маленький значок по центру большого холста (иногда с едва заметной рамкой).
func cropOpaque(img *image.NRGBA) *image.NRGBA {
	b := img.Bounds()
	minX, minY, maxX, maxY := b.Max.X, b.Max.Y, -1, -1
	for y := b.Min.Y; y < b.Max.Y; y++ {
		row := img.Pix[img.PixOffset(b.Min.X, y):img.PixOffset(b.Max.X, y)]
		for x := 0; x < b.Dx(); x++ {
			if row[x*4+3] >= 128 {
				px := b.Min.X + x
				if px < minX {
					minX = px
				}
				if px > maxX {
					maxX = px
				}
				if y < minY {
					minY = y
				}
				if y > maxY {
					maxY = y
				}
			}
		}
	}
	if maxX < minX || maxY < minY {
		return img
	}
	return img.SubImage(image.Rect(minX, minY, maxX+1, maxY+1)).(*image.NRGBA)
}
