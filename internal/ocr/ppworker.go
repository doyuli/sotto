package ocr

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"io"
	"os/exec"

	"sotto/internal/ocr/pipeline"
)

// The parent owns layout and fallback. Only the raw local result crosses the pipe.
type ppReply struct {
	Result           pipeline.Result
	InitializationUS int64
	Error            string
	Limited          bool
	InitFailed       bool
}

func startPPOCRWorker(cmd *exec.Cmd) (recognizeFunc, <-chan struct{}, error) {
	input, err := cmd.StdinPipe()
	if err != nil {
		return nil, nil, fmt.Errorf("ocr: open PP-OCR input: %w", err)
	}
	var output bytes.Buffer
	cmd.Stdout = &output
	if err := cmd.Start(); err != nil {
		_ = input.Close()
		return nil, nil, fmt.Errorf("ocr: start PP-OCR worker: %w", err)
	}
	done := make(chan struct{})
	var runErr error
	go func() {
		runErr = cmd.Wait()
		close(done)
	}()
	return func(ctx context.Context, img image.Image, _ string) (Text, error) {
		text := Text{Engine: "ppocr-v6-small"}
		var sendErr error
		select {
		case <-done:
		default:
			var pixels io.Reader
			pixels, sendErr = workerImageReader(ctx, img)
			if sendErr == nil {
				_, sendErr = io.Copy(input, pixels)
			}
			_ = input.Close()
			<-done
		}
		if canceled := ctx.Err(); canceled != nil {
			return text, canceled
		}
		if runErr != nil {
			return text, fmt.Errorf("ocr: run PP-OCR worker: %w", runErr)
		}
		if sendErr != nil && output.Len() == 0 {
			return text, fmt.Errorf("ocr: send PP-OCR image: %w", sendErr)
		}
		return decodeWorkerReply(text, output.Bytes())
	}, done, nil
}

func decodeWorkerReply(text Text, output []byte) (Text, error) {
	var reply ppReply
	if err := json.Unmarshal(output, &reply); err != nil {
		return text, fmt.Errorf("ocr: decode PP-OCR reply: %w", err)
	}
	text.Diagnostics, text.timings.Pipeline = reply.Result.Diagnostics, reply.Result.Timings
	text.timings.InitializationUS = reply.InitializationUS
	if reply.Error != "" {
		if reply.InitFailed {
			return text, fmt.Errorf("%w: %s", errLocalUnavailable, reply.Error)
		}
		if reply.Limited {
			return text, fmt.Errorf("%w: %s", pipeline.ErrLimit, reply.Error)
		}
		return text, errors.New(reply.Error)
	}
	text.Lines = reply.Result.Lines
	return text, nil
}

func writeWorkerReply(out io.Writer, reply ppReply, err error) error {
	if err != nil {
		reply.Error = err.Error()
		reply.Limited = errors.Is(err, pipeline.ErrLimit)
	}
	if err := json.NewEncoder(out).Encode(reply); err != nil {
		return fmt.Errorf("ocr: write worker reply: %w", err)
	}
	return nil
}

const (
	workerRGBA byte = iota
	workerNRGBA
	workerRGBA64
)

// Preserve premultiplied and straight alpha, including the 16-bit samples
// supplied by generic image.Image implementations. Snip's RGBA needs no copy.
func workerImageReader(ctx context.Context, img image.Image) (io.Reader, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validateImage(img); err != nil {
		return nil, err
	}
	b := img.Bounds()
	var pix []byte
	var stride int
	format, bpp := workerRGBA, 4
	switch src := img.(type) {
	case *image.RGBA:
		pix, stride = src.Pix, src.Stride
	case *image.NRGBA:
		format, pix, stride = workerNRGBA, src.Pix, src.Stride
	case *image.RGBA64:
		format, bpp, pix, stride = workerRGBA64, 8, src.Pix, src.Stride
	default:
		buf := image.NewRGBA64(b)
		for y := b.Min.Y; y < b.Max.Y; y++ {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			row := image.Rect(b.Min.X, y, b.Max.X, y+1)
			draw.Draw(buf, row, img, row.Min, draw.Src)
		}
		format, bpp, pix, stride = workerRGBA64, 8, buf.Pix, buf.Stride
	}
	var header [9]byte
	header[0] = format
	binary.LittleEndian.PutUint32(header[1:5], uint32(b.Dx()))
	binary.LittleEndian.PutUint32(header[5:9], uint32(b.Dy()))
	rows := []io.Reader{bytes.NewReader(header[:])}
	width := b.Dx() * bpp
	if stride == width {
		return io.MultiReader(rows[0], bytes.NewReader(pix[:width*b.Dy()])), nil
	}
	// A subimage may have a larger stride and unrelated pixels after its last row.
	for y := range b.Dy() {
		rows = append(rows, bytes.NewReader(pix[y*stride:y*stride+width]))
	}
	return io.MultiReader(rows...), nil
}

func readWorkerImage(in io.Reader) (image.Image, error) {
	var header [9]byte
	if _, err := io.ReadFull(in, header[:]); err != nil {
		return nil, err
	}
	w, h := int(binary.LittleEndian.Uint32(header[1:5])), int(binary.LittleEndian.Uint32(header[5:9]))
	if err := validateImageSize(w, h); err != nil {
		return nil, err
	}
	b := image.Rect(0, 0, w, h)
	var img image.Image
	var pix []byte
	switch header[0] {
	case workerRGBA:
		m := image.NewRGBA(b)
		img, pix = m, m.Pix
	case workerNRGBA:
		m := image.NewNRGBA(b)
		img, pix = m, m.Pix
	case workerRGBA64:
		m := image.NewRGBA64(b)
		img, pix = m, m.Pix
	default:
		return nil, fmt.Errorf("unknown worker pixel format %d", header[0])
	}
	_, err := io.ReadFull(in, pix)
	return img, err
}
