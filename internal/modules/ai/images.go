package ai

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const maxImageLines = 12

// imageFacts lists the embedded raster images with their effective resolution (pdfimages -list).
// Empty when poppler is missing or fails. Vector graphics do not appear in the list.
func imageFacts(ctx context.Context, pdf []byte) string {
	if _, err := exec.LookPath("pdfimages"); err != nil {
		return ""
	}
	f, err := os.CreateTemp("", "lc-images-*.pdf")
	if err != nil {
		return ""
	}
	defer os.Remove(f.Name())
	_, werr := f.Write(pdf)
	f.Close()
	if werr != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "pdfimages", "-list", f.Name()).Output()
	if err != nil {
		return ""
	}
	return formatImageList(string(out))
}

type rasterImage struct {
	page, w, h int
	ppi        float64
}

// formatImageList parses `pdfimages -list` output:
// page num type width height color comp bpc enc interp object ID x-ppi y-ppi size ratio
func formatImageList(list string) string {
	var imgs []rasterImage
	for _, line := range strings.Split(list, "\n") {
		c := strings.Fields(line)
		if len(c) < 14 || c[2] != "image" { // skips the header, smasks and masks
			continue
		}
		page, _ := strconv.Atoi(c[0])
		w, _ := strconv.Atoi(c[3])
		h, _ := strconv.Atoi(c[4])
		x, _ := strconv.ParseFloat(c[12], 64)
		y, _ := strconv.ParseFloat(c[13], 64)
		if page == 0 || x <= 0 || y <= 0 {
			continue
		}
		ppi := x
		if y < ppi {
			ppi = y
		}
		imgs = append(imgs, rasterImage{page, w, h, ppi})
	}
	var b strings.Builder
	if len(imgs) == 0 {
		return "Embedded raster images: none (all figures are vector graphics or text)\n"
	}
	fmt.Fprintf(&b, "Embedded raster images: %d (effective resolution as placed on the page; images under 50 px on a side are ignored below)\n", len(imgs))
	shown := 0
	for _, im := range imgs {
		if im.w < 50 || im.h < 50 {
			continue
		}
		if shown == maxImageLines {
			b.WriteString("- ...\n")
			break
		}
		fmt.Fprintf(&b, "- page %d: %dx%d px, %.0f ppi\n", im.page, im.w, im.h, im.ppi)
		shown++
	}
	return b.String()
}
