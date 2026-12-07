package ocr

import (
	"bytes"
	"context"
	"image"
)

func solidColor(ctx context.Context, img image.Image) (bool, error) {
	bounds := img.Bounds()
	switch pixels := img.(type) {
	case *image.RGBA:
		return solidPacked(ctx, pixels.Pix, pixels.Stride, bounds.Size(), 4)
	case *image.NRGBA:
		return solidPacked(ctx, pixels.Pix, pixels.Stride, bounds.Size(), 4)
	case *image.RGBA64:
		return solidPacked(ctx, pixels.Pix, pixels.Stride, bounds.Size(), 8)
	case *image.NRGBA64:
		return solidPacked(ctx, pixels.Pix, pixels.Stride, bounds.Size(), 8)
	}
	red, green, blue, alpha := img.At(bounds.Min.X, bounds.Min.Y).RGBA()
	for row := bounds.Min.Y; row < bounds.Max.Y; row++ {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		for col := bounds.Min.X; col < bounds.Max.X; col++ {
			r, g, b, a := img.At(col, row).RGBA()
			if r != red || g != green || b != blue || a != alpha {
				return false, nil
			}
		}
	}
	return true, ctx.Err()
}

func solidPacked(ctx context.Context, pixels []byte, stride int, size image.Point, pixelBytes int) (bool, error) {
	width := size.X * pixelBytes
	firstRow := pixels[:width]
	if !bytes.Equal(firstRow[:width-pixelBytes], firstRow[pixelBytes:]) {
		return false, nil
	}
	for row := 1; row < size.Y; row++ {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		start := row * stride
		if !bytes.Equal(firstRow, pixels[start:start+width]) {
			return false, nil
		}
	}
	return true, ctx.Err()
}
