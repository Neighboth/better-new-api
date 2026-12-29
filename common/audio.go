package common

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"

	"github.com/abema/go-mp4"
	"github.com/go-audio/aiff"
	"github.com/go-audio/wav"
	"github.com/jfreymuth/oggvorbis"
	"github.com/mewkiz/flac"
	"github.com/pkg/errors"
	"github.com/tcolgate/mp3"
	"github.com/yapingcat/gomedia/go-codec"
)

// GetAudioDuration 使用纯 Go 库获取音频文件的时长（秒）。
// 它不再依赖外部的 ffmpeg 或 ffprobe 程序。
func GetAudioDuration(ctx context.Context, f io.ReadSeeker, ext string) (duration float64, err error) {
	SysLog(fmt.Sprintf("GetAudioDuration: ext=%s", ext))
	// 根据文件扩展名选择解析器
	switch ext {
	case ".mp3":
		duration, err = getMP3Duration(f)
	case ".wav":
		duration, err = getWAVDuration(f)
	case ".flac":
		duration, err = getFLACDuration(ctx, f)
	case ".m4a", ".mp4":
		duration, err = getM4ADuration(f)
	case ".ogg", ".oga", ".opus":
		duration, err = getOGGDuration(f)
		if err != nil {
			duration, err = getOpusDuration(f)
		}
	case ".aiff", ".aif", ".aifc":
		duration, err = getAIFFDuration(f)
	case ".webm":
		duration, err = getWebMDuration(f)
	case ".aac":
		duration, err = getAACDuration(f)
	default:
		return 0, fmt.Errorf("unsupported audio format: %s", ext)
	}
	SysLog(fmt.Sprintf("GetAudioDuration: duration=%f", duration))
	return duration, err
}

// getMP3Duration 解析 MP3 文件以获取时长。
// 注意：对于 VBR (Variable Bitrate) MP3，这个估算可能不完全精确，但通常足够好。
// FFmpeg 在这种情况下会扫描整个文件来获得精确值，但这里的库提供了快速估算。
func getMP3Duration(r io.Reader) (float64, error) {
	d := mp3.NewDecoder(r)
	var f mp3.Frame
	skipped := 0
	duration := 0.0

	for {
		if err := d.Decode(&f, &skipped); err != nil {
			if err == io.EOF {
				break
			}
			return 0, errors.Wrap(err, "failed to decode mp3 frame")
		}
		duration += f.Duration().Seconds()
	}
	return duration, nil
}

// getWAVDuration 解析 WAV 文件头以获取时长。
func getWAVDuration(r io.ReadSeeker) (float64, error) {
	// 1. 强制复位指针
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return 0, err
	}

	dec := wav.NewDecoder(r)

	// IsValidFile 会读取 fmt 块
	if !dec.IsValidFile() {
		return 0, errors.New("invalid wav file")
	}

	// 尝试寻找 data 块
	if err := dec.FwdToPCM(); err != nil {
		return 0, errors.Wrap(err, "failed to find PCM data chunk")
	}

	pcmSize := int64(dec.PCMSize)

	currentPos, err := r.Seek(0, io.SeekCurrent)
	if err != nil {
		return 0, err
	}
	endPos, err := r.Seek(0, io.SeekEnd)
	if err != nil {
		return 0, err
	}
	if _, err := r.Seek(currentPos, io.SeekStart); err != nil {
		return 0, err
	}
	available := endPos - currentPos
	// Streaming WAV writers may leave the size unknown. Ordinary declared
	// sizes must fit the bytes actually received, rather than billing a header.
	if pcmSize == 0 || uint64(pcmSize) == uint64(^uint32(0)) {
		pcmSize = available
	}
	if pcmSize < 0 || pcmSize > available {
		return 0, errors.New("truncated wav data chunk")
	}

	numChans := int64(dec.NumChans)
	bitDepth := int64(dec.BitDepth)
	sampleRate := float64(dec.SampleRate)

	if sampleRate == 0 || numChans == 0 || bitDepth == 0 {
		return 0, errors.New("invalid wav header metadata")
	}

	bytesPerFrame := numChans * (bitDepth / 8)
	if bytesPerFrame == 0 || pcmSize%bytesPerFrame != 0 {
		return 0, errors.New("invalid byte depth calculation")
	}

	totalFrames := pcmSize / bytesPerFrame

	durationSeconds := float64(totalFrames) / sampleRate
	return durationSeconds, nil
}

// getFLACDuration validates frames rather than trusting STREAMINFO alone.
func getFLACDuration(ctx context.Context, r io.Reader) (float64, error) {
	stream, err := flac.New(r)
	if err != nil {
		return 0, errors.Wrap(err, "failed to parse flac stream")
	}
	defer stream.Close()

	if stream.Info.SampleRate == 0 {
		return 0, errors.New("invalid flac sample rate")
	}
	var samples uint64
	for {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		frame, err := stream.ParseNext()
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, errors.Wrap(err, "failed to decode flac frame")
		}
		samples += uint64(frame.BlockSize)
	}
	if stream.Info.NSamples != 0 && stream.Info.NSamples != samples {
		return 0, errors.New("flac sample count does not match STREAMINFO")
	}
	return float64(samples) / float64(stream.Info.SampleRate), nil
}

// getM4ADuration 解析 M4A/MP4 文件的 'mvhd' box。
func getM4ADuration(r io.ReadSeeker) (float64, error) {
	// go-mp4 库需要 ReadSeeker 接口
	info, err := mp4.Probe(r)
	if err != nil {
		return 0, errors.Wrap(err, "failed to probe m4a/mp4 file")
	}
	// 时长 = Duration / Timescale
	return float64(info.Duration) / float64(info.Timescale), nil
}

// getOGGDuration 解析 OGG/Vorbis 文件以获取时长。
func getOGGDuration(r io.ReadSeeker) (float64, error) {
	// 重置 reader 到开头
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return 0, errors.Wrap(err, "failed to seek ogg file")
	}

	reader, err := oggvorbis.NewReader(r)
	if err != nil {
		return 0, errors.Wrap(err, "failed to create ogg vorbis reader")
	}

	// 计算时长 = 总采样数 / 采样率
	// 需要读取整个文件来获取总采样数
	channels := reader.Channels()
	sampleRate := reader.SampleRate()

	// 估算方法：读取到文件结尾
	var totalSamples int64
	buf := make([]float32, 4096*channels)
	for {
		n, err := reader.Read(buf)
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, errors.Wrap(err, "failed to read ogg samples")
		}
		totalSamples += int64(n / channels)
	}

	duration := float64(totalSamples) / float64(sampleRate)
	return duration, nil
}

// getOpusDuration 解析 Opus 文件（在 OGG 容器中）以获取时长。
func getOpusDuration(r io.ReadSeeker) (float64, error) {
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return 0, errors.Wrap(err, "failed to seek opus file")
	}

	var granulePos, preSkip uint64
	var serial uint32
	var pages int
	var ended bool
	var header [27]byte
	for {
		_, err := io.ReadFull(r, header[:])
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, errors.Wrap(err, "failed to read opus/ogg page")
		}
		if string(header[:4]) != "OggS" || header[4] != 0 || ended {
			return 0, errors.New("invalid opus/ogg page")
		}
		pageSerial := binary.LittleEndian.Uint32(header[14:18])
		if pages == 0 {
			serial = pageSerial
		} else if pageSerial != serial {
			return 0, errors.New("unsupported multiplexed or chained opus stream")
		}
		segmentTable := make([]byte, int(header[26]))
		if _, err := io.ReadFull(r, segmentTable); err != nil {
			return 0, errors.Wrap(err, "truncated opus/ogg segment table")
		}
		var pageSize int
		for _, segSize := range segmentTable {
			pageSize += int(segSize)
		}
		payload := make([]byte, pageSize) // At most 255 * 255 bytes per page.
		if _, err := io.ReadFull(r, payload); err != nil {
			return 0, errors.Wrap(err, "truncated opus/ogg page payload")
		}
		if pages == 0 {
			if len(payload) < 19 || string(payload[:8]) != "OpusHead" || header[5]&2 == 0 {
				return 0, errors.New("missing opus identification header")
			}
			preSkip = uint64(binary.LittleEndian.Uint16(payload[10:12]))
		}
		position := binary.LittleEndian.Uint64(header[6:14])
		if position != ^uint64(0) {
			granulePos = position
		}
		ended = header[5]&4 != 0
		pages++
	}
	if !ended || granulePos < preSkip {
		return 0, errors.New("incomplete opus stream")
	}
	return float64(granulePos-preSkip) / 48000, nil
}

// getAIFFDuration 解析 AIFF 文件头以获取时长。
func getAIFFDuration(r io.ReadSeeker) (float64, error) {
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return 0, errors.Wrap(err, "failed to seek aiff file")
	}

	dec := aiff.NewDecoder(r)
	if !dec.IsValidFile() {
		return 0, errors.New("invalid aiff file")
	}

	d, err := dec.Duration()
	if err != nil {
		return 0, errors.Wrap(err, "failed to get aiff duration")
	}

	return d.Seconds(), nil
}

// getWebMDuration 解析 WebM 文件以获取时长。
// WebM 使用 Matroska 容器格式
func getWebMDuration(r io.ReadSeeker) (float64, error) {
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return 0, errors.Wrap(err, "failed to seek webm file")
	}

	// WebM/Matroska 文件的解析比较复杂
	// 这里提供一个简化的实现，读取 EBML 头部
	// 对于完整的 WebM 解析，可能需要使用专门的库

	// 简单实现：查找 Duration 元素
	// WebM Duration 的 Element ID 是 0x4489
	// 这是一个简化版本，可能不适用于所有 WebM 文件
	buf := make([]byte, 8192)
	n, err := r.Read(buf)
	if err != nil && err != io.EOF {
		return 0, errors.Wrap(err, "failed to read webm file")
	}

	// 尝试查找 Duration 元素（这是一个简化的方法）
	// 实际的 WebM 解析需要完整的 EBML 解析器
	// 这里返回错误，建议使用专门的库
	if n > 0 {
		// 检查 EBML 标识
		if len(buf) >= 4 && binary.BigEndian.Uint32(buf[0:4]) == 0x1A45DFA3 {
			// 这是一个有效的 EBML 文件
			// 但完整解析需要更复杂的逻辑
			return 0, errors.New("webm duration parsing requires full EBML parser (consider using ffprobe for webm files)")
		}
	}

	return 0, errors.New("failed to parse webm file")
}

// getAACDuration 解析 AAC (ADTS格式) 文件以获取时长。
// 使用 gomedia 库来解析 AAC ADTS 帧
func getAACDuration(r io.ReadSeeker) (float64, error) {
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return 0, errors.Wrap(err, "failed to seek aac file")
	}

	var duration float64
	var header [7]byte
	for {
		_, err := io.ReadFull(r, header[:])
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, errors.Wrap(err, "truncated aac header")
		}
		sampleIndex := int(header[2] >> 2 & 15)
		if header[0] != 0xff || header[1]&0xf6 != 0xf0 || sampleIndex > 12 {
			return 0, errors.New("invalid aac ADTS header")
		}
		frameSize := int(header[3]&3)<<11 | int(header[4])<<3 | int(header[5]>>5)
		headerSize := 7
		if header[1]&1 == 0 {
			headerSize = 9 // Includes the optional CRC.
		}
		if frameSize <= headerSize {
			return 0, errors.New("invalid aac frame size")
		}
		if _, err := io.CopyN(io.Discard, r, int64(frameSize-len(header))); err != nil {
			return 0, errors.Wrap(err, "truncated aac frame")
		}
		samples := 1024 * (int(header[6]&3) + 1)
		duration += float64(samples) / float64(codec.AACSampleIdxToSample(sampleIndex))
	}
	if duration == 0 {
		return 0, errors.New("no valid aac frames found")
	}
	return duration, nil
}
