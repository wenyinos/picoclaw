//go:build !goolm

package matrix

import (
	"context"
	"fmt"
)

// startE2EE is unavailable without the pure-Go Olm build tag.
func (c *MatrixChannel) startE2EE(ctx context.Context, mode string) error {
	return fmt.Errorf("matrix: E2EE support requires building with -tags goolm")
}
