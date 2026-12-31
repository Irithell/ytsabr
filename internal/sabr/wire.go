// Package sabr downloads media tracks over the server-driven streaming protocol of YouTube.
package sabr

import (
	"bufio"
	"encoding/binary"
	"io"

	"github.com/Irithell/ytsabr/internal/errors"
)

// message is a Protocol Buffers message under construction.
type message []byte

// integer appends a varint field.
func (m message) integer(field int, value uint64) message {
	return binary.AppendUvarint(binary.AppendUvarint(m, uint64(field)<<3), value)
}

// bytes appends a length-delimited field.
func (m message) bytes(field int, value []byte) message {
	m = binary.AppendUvarint(binary.AppendUvarint(m, uint64(field)<<3|2), uint64(len(value)))
	return append(m, value...)
}

// text appends a string field and omits an empty value.
func (m message) text(field int, value string) message {
	if value == "" {
		return m
	}
	return m.bytes(field, []byte(value))
}

// fields holds the decoded fields of a message by number.
type fields struct {
	integers map[int][]uint64
	bytes    map[int][]byte
}

// integer returns the last varint of a field, or zero.
func (f fields) integer(field int) int64 {
	values := f.integers[field]
	if len(values) == 0 {
		return 0
	}
	return int64(values[len(values)-1])
}

var errMalformed = errors.New(errors.StreamFailed, "invalid protocol buffer data")

// decode reads the fields of a message. Repeated byte fields keep the last value.
func decode(data []byte) (fields, error) {
	result := fields{integers: map[int][]uint64{}, bytes: map[int][]byte{}}
	for len(data) > 0 {
		tag, size := binary.Uvarint(data)
		if size <= 0 {
			return result, errMalformed
		}
		data = data[size:]
		field := int(tag >> 3)
		switch tag & 7 {
		case 0:
			value, size := binary.Uvarint(data)
			if size <= 0 {
				return result, errMalformed
			}
			result.integers[field] = append(result.integers[field], value)
			data = data[size:]
		case 2:
			length, size := binary.Uvarint(data)
			if size <= 0 || length > uint64(len(data)-size) {
				return result, errMalformed
			}
			end := size + int(length)
			result.bytes[field] = data[size:end]
			data = data[end:]
		case 1, 5:
			width := 8
			if tag&7 == 5 {
				width = 4
			}
			if len(data) < width {
				return result, errMalformed
			}
			data = data[width:]
		default:
			return result, errMalformed
		}
	}
	return result, nil
}

// maxPart limits the size of one UMP part.
const maxPart = 64 << 20

// readPart reads one UMP part. It returns io.EOF only between parts.
func readPart(reader *bufio.Reader) (kind int, payload []byte, err error) {
	kind, err = readSize(reader)
	if err != nil {
		return 0, nil, err
	}
	size, err := readSize(reader)
	if err == nil && size > maxPart {
		err = errors.New(errors.StreamFailed, "UMP part exceeds the size limit")
	}
	if err == nil {
		payload = make([]byte, size)
		_, err = io.ReadFull(reader, payload)
	}
	if err == io.EOF {
		err = io.ErrUnexpectedEOF
	}
	return kind, payload, err
}

// readSize reads a UMP variable-length integer, whose first byte defines the length.
func readSize(reader *bufio.Reader) (int, error) {
	first, err := reader.ReadByte()
	if err != nil {
		return 0, err
	}
	extra := 0
	for bit := byte(0x80); extra < 4 && first&bit != 0; bit >>= 1 {
		extra++
	}
	var rest [4]byte
	if _, err := io.ReadFull(reader, rest[:extra]); err != nil {
		return 0, io.ErrUnexpectedEOF
	}
	high := int(binary.LittleEndian.Uint32(rest[:]))
	if extra == 4 {
		return high, nil
	}
	return int(first&(0x7f>>extra)) | high<<(7-extra), nil
}
