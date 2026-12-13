//go:build !((amd64 || arm64 || 386 || arm) && !race && !nosilk)

package silk

const available = false

func encodePCM([]byte) ([]byte, error) {
	return nil, ErrUnsupported
}
