package cache

import "fmt"

// Mode là chế độ thí nghiệm. Hai chế độ chỉ khác nhau ở việc có dùng Singleflight.
type Mode string

const (
	ModeBaseline  Mode = "baseline"  // không chống cache stampede
	ModeTreatment Mode = "treatment" // dùng Singleflight
)

func ParseMode(s string) (Mode, error) {
	switch m := Mode(s); m {
	case ModeBaseline, ModeTreatment:
		return m, nil
	}
	return "", fmt.Errorf("mode must be %q or %q, got %q", ModeBaseline, ModeTreatment, s)
}
