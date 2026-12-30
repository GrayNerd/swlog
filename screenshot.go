package main

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// startScreenshotRoutine shows the window without taking focus, waits for it to
// load and draw about 120 frames, saves a PNG picture and quits the app.
// The returned channel is closed once the picture has been attempted.
func startScreenshotRoutine(app *application.App, win *application.WebviewWindow, outPath string, exitCode *int) <-chan struct{} {
	done := make(chan struct{})
	loaded := make(chan struct{}, 1)
	win.OnWindowEvent(events.Common.WindowShow, func(_ *application.WindowEvent) {
		select {
		case loaded <- struct{}{}:
		default:
		}
	})

	var once sync.Once
	finish := func(err error) {
		once.Do(func() {
			if err != nil {
				log.Printf("screenshot failed: %v", err)
				*exitCode = 1
			}
			app.Quit()
			close(done)
		})
	}

	go func() {
		// Give the GTK main loop a moment, then show the window without focus.
		time.Sleep(250 * time.Millisecond)
		application.InvokeSync(func() {
			ptr := win.NativeWindow()
			prepareNoFocus(ptr)
			if runtime.GOOS == "linux" {
				showNoFocus(ptr)
			} else {
				win.Show()
			}
		})

		// Wait until the page has loaded (or a safety timeout).
		select {
		case <-loaded:
		case <-time.After(10 * time.Second):
		}

		// About 120 frames at 60 frames per second, letting the page settle.
		time.Sleep(2200 * time.Millisecond)

		abs, err := filepath.Abs(outPath)
		if err != nil {
			finish(err)
			return
		}
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			finish(err)
			return
		}

		var captureErr error
		for attempt := 0; attempt < 5; attempt++ {
			captureErr = captureWindow(win, abs)
			if captureErr == nil {
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
		finish(captureErr)
	}()

	return done
}

// captureWindow saves a picture of the app window to path.
func captureWindow(win *application.WebviewWindow, path string) error {
	switch runtime.GOOS {
	case "linux":
		return captureWindowLinux(win, path)
	case "windows":
		return captureWindowWindows(win, path)
	case "darwin":
		return captureWindowDarwin(win, path)
	default:
		return fmt.Errorf("screenshots are not supported on %s", runtime.GOOS)
	}
}

func captureWindowLinux(win *application.WebviewWindow, path string) error {
	var xid uint64
	application.InvokeSync(func() {
		xid = windowXID(win.NativeWindow())
	})

	if xid != 0 {
		id := "0x" + strconv.FormatUint(xid, 16)
		cmd := exec.Command("import", "-window", id, path)
		if out, err := cmd.CombinedOutput(); err == nil {
			return verifyPNG(path)
		} else {
			log.Printf("window capture with id %s failed: %v: %s", id, err, strings.TrimSpace(string(out)))
		}
	}

	// Fallback: capture the whole screen and crop it to the window's bounds.
	bounds := win.Bounds()
	cmd := exec.Command("import", "-window", "root", "png:-")
	raw, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("capture screen: %w", err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("decode screen capture: %w", err)
	}
	rect := image.Rect(bounds.X, bounds.Y, bounds.X+bounds.Width, bounds.Y+bounds.Height)
	if rect.Empty() || !rect.In(img.Bounds()) {
		rect = img.Bounds()
	}
	cropped := image.NewRGBA(image.Rect(0, 0, rect.Dx(), rect.Dy()))
	for y := 0; y < rect.Dy(); y++ {
		for x := 0; x < rect.Dx(); x++ {
			cropped.Set(x, y, img.At(rect.Min.X+x, rect.Min.Y+y))
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := png.Encode(f, cropped); err != nil {
		return err
	}
	return verifyPNG(path)
}

func captureWindowWindows(win *application.WebviewWindow, path string) error {
	b := win.Bounds()
	w, h := b.Width, b.Height
	if w <= 0 || h <= 0 {
		w, h = 1280, 820
	}
	script := fmt.Sprintf(`Add-Type -AssemblyName System.Drawing
$bmp = New-Object System.Drawing.Bitmap(%d, %d)
$g = [System.Drawing.Graphics]::FromImage($bmp)
$g.CopyFromScreen(%d, %d, 0, 0, $bmp.Size)
$bmp.Save('%s', [System.Drawing.Imaging.ImageFormat]::Png)
$g.Dispose(); $bmp.Dispose()`, w, h, b.X, b.Y, strings.ReplaceAll(path, "'", "''"))
	cmd := exec.Command("powershell", "-NoProfile", "-Command", script)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("capture window: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return verifyPNG(path)
}

func captureWindowDarwin(win *application.WebviewWindow, path string) error {
	b := win.Bounds()
	if b.Width <= 0 || b.Height <= 0 {
		return fmt.Errorf("window has no size yet")
	}
	rect := fmt.Sprintf("%d,%d,%d,%d", b.X, b.Y, b.Width, b.Height)
	cmd := exec.Command("screencapture", "-x", "-R", rect, path)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("capture window: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return verifyPNG(path)
}

func verifyPNG(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.Size() == 0 {
		return fmt.Errorf("saved picture is empty")
	}
	_, err = png.DecodeConfig(f)
	if err != nil {
		return fmt.Errorf("saved picture is not a valid PNG: %w", err)
	}
	return nil
}
