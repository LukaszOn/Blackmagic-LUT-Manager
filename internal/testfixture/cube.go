// Package testfixture generates synthetic files for software tests only.
package testfixture

import (
	"fmt"
	"strings"
)

// Identity33 changes R fastest, then G, then B, as specified by IRIDAS CUBE.
func Identity33() string {
	var b strings.Builder
	b.WriteString("# Generated locally; not a hardware verification fixture\nTITLE \"Identity 33\"\nLUT_3D_SIZE 33\nDOMAIN_MIN 0 0 0\nDOMAIN_MAX 1 1 1\n")
	for blue := 0; blue < 33; blue++ {
		for green := 0; green < 33; green++ {
			for red := 0; red < 33; red++ {
				fmt.Fprintf(&b, "%.8f %.8f %.8f\n", float64(red)/32, float64(green)/32, float64(blue)/32)
			}
		}
	}
	return b.String()
}
