package chat

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	_ "golang.org/x/image/webp"
)

const maxImageBytes = 24 << 20
const maxImagePixels = 32_000_000

var errImageTooLarge = fmt.Errorf("image exceeds %d MiB", maxImageBytes>>20)

type attachment struct {
	name, path string
}

func fileImage(dir, path string) (attachment, error) {
	// O_NONBLOCK lets us reject a FIFO without waiting for a writer.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return attachment{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return attachment{}, err
	}
	if !info.Mode().IsRegular() {
		return attachment{}, fmt.Errorf("%s is not a regular file", path)
	}
	if info.Size() > maxImageBytes {
		return attachment{}, errImageTooLarge
	}
	data, err := readImageBytes(f)
	if err != nil {
		return attachment{}, err
	}
	return storeImage(dir, filepath.Base(path), data)
}

func readImageBytes(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxImageBytes+1))
	if len(data) > maxImageBytes {
		return nil, errImageTooLarge
	}
	return data, err
}

// Store an immutable copy for delivery, retries and recaps until the room closes.
func storeImage(dir, name string, data []byte) (attachment, error) {
	// Importing the equation renderer also registers SVG with image.DecodeConfig.
	// The chat attachment formats are raster images.
	switch http.DetectContentType(data) {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
	default:
		return attachment{}, errors.New("expected a PNG, JPEG, GIF or WebP image")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return attachment{}, fmt.Errorf("expected a PNG, JPEG, GIF or WebP image: %w", err)
	}
	if cfg.Height <= 0 || cfg.Width <= 0 || cfg.Width > maxImagePixels/cfg.Height {
		return attachment{}, errors.New("image exceeds 32 megapixels or has invalid dimensions")
	}
	name = strings.Join(strings.Fields(plainText(name)), " ")
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	if stem == "" || len(stem) > 200 {
		stem = "image"
	}
	f, err := os.CreateTemp(dir, stem+"-*."+format)
	if err != nil {
		return attachment{}, err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		os.Remove(f.Name())
		return attachment{}, err
	}
	return attachment{name: name, path: f.Name()}, nil
}

var errNoClipboardImage = errors.New("clipboard has no image")

// Read a PNG from the macOS pasteboard without interpreting any clipboard text
// as a script. Screenshots may offer TIFF instead of PNG.
const pasteboardImage = `
ObjC.import('AppKit')
const pb = $.NSPasteboard.generalPasteboard
let data = pb.dataForType('public.png')
if (data.isNil()) {
    const tiff = pb.dataForType('public.tiff')
    if (!tiff.isNil()) {
        const rep = $.NSBitmapImageRep.imageRepWithData(tiff)
        if (!rep.isNil()) data = rep.representationUsingTypeProperties($.NSBitmapImageFileTypePNG, $({}))
    }
}
if (!data.isNil()) $.NSFileHandle.fileHandleWithStandardOutput.writeData(data)
void 0`

func clipboardImage(dir string) (attachment, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	name := "clipboard.png"
	if runtime.GOOS == "darwin" {
		cmd = exec.CommandContext(ctx, "osascript", "-l", "JavaScript", "-e", pasteboardImage)
	} else {
		var program string
		var list, read []string
		if os.Getenv("WAYLAND_DISPLAY") != "" {
			program, list, read = "wl-paste", []string{"--list-types"}, []string{"--type"}
		} else {
			program, list, read = "xclip", []string{"-selection", "clipboard", "-o", "-t", "TARGETS"}, []string{"-selection", "clipboard", "-o", "-t"}
		}
		types, err := exec.CommandContext(ctx, program, list...).Output()
		if err != nil {
			return attachment{}, errNoClipboardImage
		}
		for _, mime := range strings.Fields(string(types)) {
			switch mime {
			case "image/png", "image/jpeg", "image/gif", "image/webp":
				name = "clipboard." + strings.TrimPrefix(mime, "image/")
				cmd = exec.CommandContext(ctx, program, append(read, mime)...)
			}
			if cmd != nil {
				break
			}
		}
		if cmd == nil {
			return attachment{}, errNoClipboardImage
		}
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return attachment{}, err
	}
	if err = cmd.Start(); err != nil {
		return attachment{}, err
	}
	data, err := readImageBytes(out)
	out.Close()
	waitErr := cmd.Wait()
	if err != nil {
		return attachment{}, err
	}
	if waitErr != nil {
		return attachment{}, fmt.Errorf("could not read clipboard image: %w", waitErr)
	}
	if len(data) == 0 {
		return attachment{}, errNoClipboardImage
	}
	return storeImage(dir, name, data)
}
