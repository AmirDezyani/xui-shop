package xui

import (
	"fmt"

	qrcode "github.com/skip2/go-qrcode"
)

// QRPNG renders the given data (typically a vless:// URL) as a PNG byte
// slice. The size is in pixels; 512 is a good default for Telegram photo
// uploads. Medium error correction balances density vs robustness for
// the long URLs that vless+reality produces.
func QRPNG(data string, sizePx int) ([]byte, error) {
	if sizePx <= 0 {
		sizePx = 512
	}
	png, err := qrcode.Encode(data, qrcode.Medium, sizePx)
	if err != nil {
		return nil, fmt.Errorf("qr encode: %w", err)
	}
	return png, nil
}
