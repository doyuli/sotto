package app

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"log"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"sotto/internal/capture"
	"sotto/internal/selection"
	"sotto/internal/ui/snip"
)

func (a *application) showSnip(task *entryTask) {
	if task.action == "imageTranslate" {
		a.snip.ShowImageTranslation(task)
		return
	}
	if task.action == "screenshot" {
		a.snip.ShowEditor(task)
		return
	}
	a.snip.Show(task, a.screenshotEngine(task.ocr))
}

func (a *application) imageStatus(message string) {
	mygo.RunOnMain(func() {
		if !a.isQuitting() {
			a.overlays.ShowStatus(message)
		}
	})
}

func (a *application) finishImage(shot *snip.Capture) {
	if !shot.Task.Valid() {
		return
	}
	if shot.Action == "copyText" || shot.Action == "color" {
		text, kind := shot.Text, "文字"
		if shot.Action == "color" {
			text, kind = shot.Color, "颜色"
		}
		if err := mygo.Clipboard.Write(transfer.TextData(text)); err != nil {
			a.imageStatus("复制" + kind + "失败")
		} else if shot.Action == "color" {
			a.imageStatus("已复制 " + text)
		}
		return
	}
	var version int64
	if shot.Action == "copy" {
		version = selection.ClipboardVersion()
	}
	go func() {
		img, err := shot.Grab()
		if !shot.Task.Valid() {
			return
		}
		if err != nil {
			a.imageStatus(capture.UserMessage(err))
			return
		}
		if shot.Action == "pin" {
			bitmap := ui.NewBitmap(img)
			mygo.RunOnMain(func() {
				if shot.Task.Valid() && !a.isQuitting() {
					a.pins.Show(img, bitmap, shot.Region)
				}
			})
			return
		}
		a.outputImage(img, shot.Action == "save", version, shot.Task.Valid)
	}()
}

func (a *application) exportPin(img image.Image, save bool) {
	version := selection.ClipboardVersion()
	go a.outputImage(img, save, version, func() bool { return !a.isQuitting() })
}

func (a *application) outputImage(img image.Image, save bool, version int64, valid func() bool) {
	var data bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&data, img); err != nil {
		a.imageStatus("图片编码失败")
		return
	}
	if !valid() {
		return
	}
	if !save {
		// The encoder already guarantees PNG. Keep the redundant full decode
		// in WriteImage off the main thread by offering a prepared representation.
		payload := transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, data.Bytes())))
		mygo.RunOnMain(func() {
			if !valid() {
				return
			}
			if version != selection.ClipboardVersion() {
				a.imageStatus("剪贴板已更新，未覆盖新内容")
				return
			}
			if err := mygo.Clipboard.Write(payload); err != nil {
				a.imageStatus("复制图片失败")
			}
		})
		return
	}
	name := time.Now().Format("Sotto-20060102-150405")
	if runtime.GOOS != "darwin" {
		name += ".png"
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Title: "保存截图", DefaultPath: name, CreateDirectories: true, Filters: []mygo.FileFilter{{Name: "PNG 图片", Extensions: []string{"png"}}}})
	if err == nil && path != "" {
		err = savePNG(path, data.Bytes())
	}
	if err != nil {
		log.Printf("save screenshot: %v", err)
		a.imageStatus("保存截图失败，请检查文件权限")
	}
}

func savePNG(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".sotto-*.png")
	if err != nil {
		return fmt.Errorf("create screenshot: %w", err)
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		return fmt.Errorf("write screenshot: %w", err)
	}
	return nil
}

func (a *application) pinClipboard() {
	if a.isQuitting() {
		return
	}
	cursor := mygo.Screen.CursorScreenPoint()
	go func() {
		data := mygo.Clipboard.ReadImage()
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			a.imageStatus("剪贴板中没有可贴的图片")
			return
		}
		if capture.ValidateImage(cfg.Width, cfg.Height) != nil {
			a.imageStatus("剪贴板图片过大")
			return
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			a.imageStatus("无法读取剪贴板图片")
			return
		}
		bitmap := ui.NewBitmap(img)
		mygo.RunOnMain(func() {
			if a.isQuitting() {
				return
			}
			work := mygo.Screen.DisplayNearestPoint(cursor).WorkArea
			a.pins.Show(img, bitmap, fitPin(img.Bounds().Size(), cursor, work))
		})
	}()
}

func fitPin(size image.Point, at mygo.Point, work mygo.Rectangle) mygo.Rectangle {
	scale := min(1., float64(work.Width)*.75/float64(size.X), float64(work.Height)*.75/float64(size.Y))
	w, h := max(1, int(math.Round(float64(size.X)*scale))), max(1, int(math.Round(float64(size.Y)*scale)))
	return mygo.Rectangle{X: max(work.X, min(at.X-w/2, work.X+work.Width-w)), Y: max(work.Y, min(at.Y-h/2, work.Y+work.Height-h)), Width: w, Height: h}
}
