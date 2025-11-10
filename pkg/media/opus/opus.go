// Copyright 2023 LiveKit, Inc.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// 	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package opus

import (
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"gopkg.in/hraban/opus.v2"

	msdk "github.com/livekit/media-sdk"
	"github.com/livekit/media-sdk/rtp"
	"github.com/livekit/media-sdk/webm"
	"github.com/livekit/protocol/logger"
)

type Sample []byte

func (s Sample) Size() int {
	return len(s)
}

func (s Sample) CopyTo(dst []byte) (int, error) {
	if len(dst) < len(s) {
		return 0, io.ErrShortBuffer
	}
	n := copy(dst, s)
	return n, nil
}

type Writer = msdk.WriteCloser[Sample]

type params struct {
	SampleRate int
	Channels   int
}

func Decode(w msdk.PCM16Writer, channels int, log logger.Logger) (Writer, error) {
	rate := w.SampleRate()
	p := params{SampleRate: rate, Channels: channels}
	log = log.WithValues("params", p)
	dec, err := opus.NewDecoder(rate, channels)
	if err != nil {
		log.Errorw("cannot initialize opus decoder", err)
		return nil, err
	}
	return &decoder{
		w:   w,
		p:   p,
		dec: dec,
		buf: make([]int16, w.SampleRate()/rtp.DefFramesPerSec),
		log: log,
	}, nil
}

func Encode(w Writer, channels int, log logger.Logger) (msdk.PCM16Writer, error) {
	rate := w.SampleRate()
	p := params{SampleRate: rate, Channels: channels}
	log = log.WithValues("params", p)
	enc, err := opus.NewEncoder(rate, channels, opus.AppVoIP)
	if err != nil {
		log.Errorw("cannot initialize opus encoder", err)
		return nil, err
	}
	samples := w.SampleRate() / rtp.DefFramesPerSec
	return &encoder{
		w:       w,
		p:       p,
		enc:     enc,
		samples: samples,
		inbuf:   make(msdk.PCM16Sample, 0, samples),
		buf:     make([]byte, 4*channels*samples),
		log:     log,
	}, nil
}

type decoder struct {
	log logger.Logger
	p   params

	mu  sync.Mutex
	w   msdk.PCM16Writer
	dec *opus.Decoder
	buf msdk.PCM16Sample

	successiveErrorCount int
}

func (d *decoder) String() string {
	return fmt.Sprintf("OPUS(decode) -> %s", d.w)
}

func (d *decoder) SampleRate() int {
	return d.w.SampleRate()
}

func (d *decoder) WriteSample(in Sample) error {
	if len(in) == 0 {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	n, err := d.dec.Decode(in, d.buf)
	if err != nil {
		// Some workflows (concatenating opus files) can cause a suprious decoding error, so ignore small amount of corruption errors
		if !errors.Is(err, opus.ErrInvalidPacket) || d.successiveErrorCount >= 5 {
			d.log.Warnw("error decoding opus sample", err)
			return err
		}
		d.log.Debugw("opus decoder failed decoding a sample", "error", err)
		d.successiveErrorCount++
		return nil
	}
	d.successiveErrorCount = 0
	return d.w.WriteSample(d.buf[:n])
}

func (d *decoder) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.w.Close()
}

type encoder struct {
	log     logger.Logger
	p       params
	samples int

	mu    sync.Mutex
	w     Writer
	enc   *opus.Encoder
	inbuf msdk.PCM16Sample
	buf   Sample

	successiveErrorCount int
}

func (e *encoder) String() string {
	return fmt.Sprintf("OPUS(encode) -> %s", e.w)
}

func (e *encoder) SampleRate() int {
	return e.w.SampleRate()
}

// getValidOpusFrameSizes returns all valid Opus frame sizes for the current sample rate.
// Opus supports frame sizes of 2.5ms, 5ms, 10ms, 20ms, 40ms, or 60ms.
// Returns frame sizes in samples per channel.
func (e *encoder) getValidOpusFrameSizes() []int {
	// Valid Opus frame sizes in samples per channel for 48kHz
	validSizes48k := []int{
		120,  // 2.5ms
		240,  // 5ms
		480,  // 10ms
		960,  // 20ms
		1920, // 40ms
		2880, // 60ms
	}

	// Scale valid sizes based on actual sample rate
	scale := float64(e.p.SampleRate) / 48000.0
	validSizes := make([]int, len(validSizes48k))
	for i, size := range validSizes48k {
		validSizes[i] = int(float64(size) * scale)
	}
	return validSizes
}

// findBestValidFrameSize finds the best valid Opus frame size for the available samples.
// Returns the frame size in total samples (including all channels).
// If exact match not found, returns the largest valid size that fits.
func (e *encoder) findBestValidFrameSize(available int) int {
	if available == 0 {
		return 0
	}

	samplesPerChannel := available / e.p.Channels
	if samplesPerChannel == 0 {
		return 0
	}

	validSizes := e.getValidOpusFrameSizes()

	// Find the largest valid frame size that fits
	bestSize := 0
	for _, size := range validSizes {
		if size <= samplesPerChannel && size > bestSize {
			bestSize = size
		}
	}

	// If we found a valid size, return it in total samples
	if bestSize > 0 {
		return bestSize * e.p.Channels
	}

	// No valid size found - return 0 to indicate we need to pad
	return 0
}

// padToValidFrameSize pads the buffer with silence to reach a valid Opus frame size.
// Returns the padded frame size in total samples, or 0 if padding is not possible.
func (e *encoder) padToValidFrameSize(available int) int {
	samplesPerChannel := available / e.p.Channels
	validSizes := e.getValidOpusFrameSizes()

	// Find the smallest valid frame size that is >= available samples per channel
	for _, size := range validSizes {
		if size >= samplesPerChannel {
			return size * e.p.Channels
		}
	}

	// If we have more than the largest valid size, use the largest
	if samplesPerChannel >= validSizes[len(validSizes)-1] {
		return validSizes[len(validSizes)-1] * e.p.Channels
	}

	return 0
}

func (e *encoder) WriteSample(in msdk.PCM16Sample) error {
	if len(in) == 0 {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.inbuf = append(e.inbuf, in...)

	// Process frames while we have enough samples
	for {
		available := len(e.inbuf)
		if available < e.samples {
			// Not enough samples yet, wait for more
			break
		}

		// Try to find a valid Opus frame size that fits our available samples
		frameSize := e.findBestValidFrameSize(available)

		// If no valid size found or we need more samples, try padding
		needsPadding := false
		if frameSize == 0 {
			// Need to pad to reach a valid frame size
			paddedSize := e.padToValidFrameSize(available)
			if paddedSize > 0 && paddedSize <= available+e.samples {
				// We can pad, but first try encoding what we have
				// Opus might accept non-standard frame sizes
				frameSize = available
				if e.p.Channels > 1 && (frameSize%e.p.Channels) != 0 {
					// Ensure even samples per channel
					frameSize = (frameSize / e.p.Channels) * e.p.Channels
				}
			} else {
				// Need more samples before we can pad to valid size
				break
			}
		} else if frameSize < available {
			// We have a valid size that fits - use it
			// Remaining samples will be processed in next iteration
		} else if frameSize > available {
			// Need to pad to reach valid size
			needsPadding = true
		}

		if frameSize == 0 {
			break
		}

		// Prepare frame for encoding
		var frame msdk.PCM16Sample
		samplesToRemove := frameSize
		if needsPadding && frameSize > available {
			// Pad with silence to reach valid frame size (zero audio loss)
			frame = make(msdk.PCM16Sample, frameSize)
			copy(frame, e.inbuf)
			// Remaining samples are already zero (silence)
			// Only remove the actual samples we had, not the padded ones
			samplesToRemove = available
		} else {
			// Use available samples
			frame = e.inbuf[:frameSize]
		}

		// Try encoding with this frame size
		n, err := e.enc.Encode(frame, e.buf)
		if err != nil {
			// Encoding failed - try alternative valid frame sizes
			validSizes := e.getValidOpusFrameSizes()
			encoded := false

			// Try all valid frame sizes from largest to smallest
			for i := len(validSizes) - 1; i >= 0; i-- {
				trySize := validSizes[i] * e.p.Channels
				if trySize <= available && trySize != frameSize {
					frame = e.inbuf[:trySize]
					n, err = e.enc.Encode(frame, e.buf)
					if err == nil {
						frameSize = trySize
						samplesToRemove = trySize
						encoded = true
						break
					}
				}
			}

			if !encoded {
				// All valid sizes failed - log error but don't discard samples
				if e.successiveErrorCount < 5 {
					e.log.Errorw("error encoding opus sample - trying to recover",
						err,
						"inputLen", len(in),
						"frameSize", frameSize,
						"requestedSize", e.samples,
						"available", available,
						"bufSize", len(e.buf),
						"encodedBytes", n,
						"channels", e.p.Channels,
						"sampleRate", e.p.SampleRate)
					e.successiveErrorCount++
				} else {
					e.log.Debugw("opus encoder failed encoding (suppressing after 5 errors)",
						"error", err,
						"frameSize", frameSize)
				}

				// After too many errors, return error but keep samples in buffer
				// This allows caller to retry or handle appropriately
				if e.successiveErrorCount >= 10 {
					return fmt.Errorf("opus encoder: too many consecutive errors: %w", err)
				}

				// Wait for more samples - maybe next frame will work
				// Don't discard any samples!
				break
			}
		}

		// Encoding succeeded - remove encoded samples from buffer
		// Only remove the actual samples we encoded, not padded silence
		sz := copy(e.inbuf, e.inbuf[samplesToRemove:])
		e.inbuf = e.inbuf[:sz]
		e.successiveErrorCount = 0

		// Write encoded output
		if err = e.w.WriteSample(e.buf[:n]); err != nil {
			return err
		}
	}

	return nil
}

func (e *encoder) flush() error {
	if len(e.inbuf) == 0 {
		return nil
	}

	available := len(e.inbuf)

	// Try to find a valid Opus frame size
	frameSize := e.findBestValidFrameSize(available)

	// If no valid size found, pad to smallest valid size
	if frameSize == 0 {
		frameSize = e.padToValidFrameSize(available)
		if frameSize == 0 {
			// Can't pad - ensure even samples per channel at least
			frameSize = available
			if e.p.Channels > 1 && (frameSize%e.p.Channels) != 0 {
				frameSize = (frameSize / e.p.Channels) * e.p.Channels
			}
		}
	}

	if frameSize == 0 {
		return nil
	}

	// Prepare frame - pad with silence if needed (zero audio loss)
	var frame msdk.PCM16Sample
	if frameSize > available {
		frame = make(msdk.PCM16Sample, frameSize)
		copy(frame, e.inbuf)
		// Remaining samples are zero (silence)
	} else {
		frame = e.inbuf[:frameSize]
	}

	// Try encoding
	n, err := e.enc.Encode(frame, e.buf)
	if err != nil {
		// Try alternative valid frame sizes
		validSizes := e.getValidOpusFrameSizes()
		encoded := false

		for i := len(validSizes) - 1; i >= 0; i-- {
			trySize := validSizes[i] * e.p.Channels
			if trySize <= available && trySize != frameSize {
				frame = e.inbuf[:trySize]
				n, err = e.enc.Encode(frame, e.buf)
				if err == nil {
					frameSize = trySize
					encoded = true
					break
				}
			}
		}

		if !encoded {
			// Log but don't fail on flush errors - this is best effort
			e.log.Debugw("error flushing opus encoder", err, "frameSize", frameSize, "available", available)
			return nil
		}
	}

	return e.w.WriteSample(e.buf[:n])
}

func (e *encoder) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	err1 := e.flush()
	err2 := e.w.Close()
	if err1 != nil {
		return err1
	}
	return err2
}

func NewWebmWriter(w io.WriteCloser, sampleRate int, sampleDur time.Duration) msdk.WriteCloser[Sample] {
	return webm.NewWriter[Sample](w, "A_OPUS", 2, sampleRate, sampleDur)
}
