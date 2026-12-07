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
}

func callPPOCRWorker(ctx context.Context, cmd *exec.Cmd, img image.Image) (Text, error) {
	text := Text{Engine: "ppocr-v6-small"}
	input, err := workerImageReader(ctx, img)
	if err != nil {
		return text, err
	}
	cmd.Stdin = input
	// Output waits for the process and the stdin copy, including when CommandContext kills it.
	output, err := cmd.Output()
	if canceled := ctx.Err(); canceled != nil {
		return text, canceled
	}
	if err != nil {
		return text, fmt.Errorf("ocr: run PP-OCR worker: %w", err)
	}
	var reply ppReply
	if err := json.Unmarshal(output, &reply); err != nil {
		return text, fmt.Errorf("ocr: decode PP-OCR reply: %w", err)
	}
	text.Diagnostics, text.timings.Pipeline = reply.Result.Diagnostics, reply.Result.Timings
	text.timings.InitializationUS = reply.InitializationUS
	if reply.Error != "" {
		if reply.Limited {
			return text, fmt.Errorf("%w: %s", pipeline.ErrLimit, reply.Error)
		}
		return text, errors.New(reply.Error)
	}
	text.Lines = reply.Result.Lines
	return text, nil
}

func servePPOCR(in io.Reader, out io.Writer, recognize func(image.Image) (ppReply, error)) error {
	img, err := readWorkerImage(in)
	if err != nil {
		return fmt.Errorf("ocr: read worker image: %w", err)
	}
	reply, err := recognize(img)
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
