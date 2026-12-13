//go:build (amd64 || arm64 || 386 || arm) && !race && !nosilk

package silk

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"unsafe"

	"github.com/wdvxdr1123/go-silk/sdk"
	"modernc.org/libc"
	"modernc.org/libc/sys/types"
)

const available = true

func encodePCM(pcm []byte) ([]byte, error) {
	tls := libc.NewTLS()
	defer tls.Close()

	var encControl sdk.SDK_EncControlStruct
	var encStatus sdk.SDK_EncControlStruct
	const packetSizeMS = 20
	encControl.FAPI_sampleRate = SampleRate
	encControl.FmaxInternalSampleRate = 24000
	encControl.FpacketSize = (packetSizeMS * SampleRate) / 1000
	encControl.FpacketLossPercentage = 0
	encControl.FuseInBandFEC = 0
	encControl.FuseDTX = 0
	encControl.Fcomplexity = 2
	encControl.FbitRate = 24000

	var encSize int32
	if ret := sdk.SDK_Get_Encoder_Size(tls, uintptr(unsafe.Pointer(&encSize))); ret != 0 {
		return nil, fmt.Errorf("silk: encoder size failed: %d", ret)
	}
	if encSize <= 0 {
		return nil, fmt.Errorf("silk: invalid encoder size %d", encSize)
	}
	psEnc := libc.Xmalloc(tls, types.Size_t(encSize))
	if psEnc == 0 {
		return nil, fmt.Errorf("silk: allocate encoder failed")
	}
	defer libc.Xfree(tls, psEnc)
	if ret := sdk.SDK_InitEncoder(tls, psEnc, uintptr(unsafe.Pointer(&encStatus))); ret != 0 {
		return nil, fmt.Errorf("silk: init encoder failed: %d", ret)
	}

	frameBytes := SampleRate / 1000 * packetSizeMS * 2 // 20 ms, int16 mono
	payload := make([]byte, 1250)
	var out bytes.Buffer
	_, _ = out.Write([]byte("\x02#!SILK_V3"))
	for offset := 0; offset < len(pcm); offset += frameBytes {
		frame := make([]byte, frameBytes)
		copy(frame, pcm[offset:])
		nBytes := int16(len(payload))
		ret := sdk.SDK_Encode(
			tls,
			psEnc,
			uintptr(unsafe.Pointer(&encControl)),
			uintptr(unsafe.Pointer(&frame[0])),
			int32(len(frame)/2),
			uintptr(unsafe.Pointer(&payload[0])),
			uintptr(unsafe.Pointer(&nBytes)),
		)
		if ret != 0 {
			return nil, fmt.Errorf("silk: encode failed: %d", ret)
		}
		if nBytes <= 0 || int(nBytes) > len(payload) {
			return nil, fmt.Errorf("silk: invalid encoded frame length %d", nBytes)
		}
		if err := binary.Write(&out, binary.LittleEndian, nBytes); err != nil {
			return nil, fmt.Errorf("silk: write frame length: %w", err)
		}
		if _, err := out.Write(payload[:nBytes]); err != nil {
			return nil, fmt.Errorf("silk: write frame: %w", err)
		}
	}
	if out.Len() <= 10 {
		return nil, ErrInvalidAudio
	}
	duration, err := Duration(out.Bytes())
	if err != nil {
		return nil, err
	}
	if duration > MaxVoiceDuration {
		return nil, ErrTooLong
	}
	return out.Bytes(), nil
}
