package pipe

import (
	"bytes"
	"testing"
)

func TestFraming(t *testing.T) {
	var b bytes.Buffer
	data := []byte{0, 1, 10, 13, 255}
	for _, kind := range []byte{Offer, Answer, KeyFrame, DeltaFrame, Input, Stats} {
		if err := Write(&b, kind, data); err != nil {
			t.Fatal(err)
		}
		p, err := Read(&b)
		if err != nil || p.Kind != kind || !bytes.Equal(p.Data, data) {
			t.Fatal(p, err)
		}
	}
	for _, bad := range [][]byte{{Offer, 0, 0, 0, 10, 1}, {Answer, 0, 0, 0, 0}, {KeyFrame, 255, 255, 255, 255}, {Input, 0, 0, 2, 1}, {0, 0, 0, 0, 1, 2}} {
		if _, err := Read(bytes.NewReader(bad)); err == nil {
			t.Fatal("accepted", bad)
		}
	}
}
