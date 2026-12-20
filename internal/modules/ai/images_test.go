package ai

import (
	"strings"
	"testing"
)

func TestFormatImageList(t *testing.T) {
	in := `page   num  type   width height color comp bpc  enc interp  object ID x-ppi y-ppi size ratio
--------------------------------------------------------------------------------------------
   2     0 image    1200   800  rgb     3   8  jpeg   no        10  0    96    96  120K  4.2%
   2     1 smask    1200   800  gray    1   8  image  no        10  0    96    96  20K  1.0%
   3     2 image     640   480  rgb     3   8  jpeg   no        12  0   310   305  60K  7%
`
	got := formatImageList(in)
	for _, want := range []string{"2 (", "page 2: 1200x800 px, 96 ppi", "page 3: 640x480 px, 305 ppi"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if !strings.Contains(formatImageList("page num type\n"), "none") {
		t.Error("expected the no-images line")
	}
}
