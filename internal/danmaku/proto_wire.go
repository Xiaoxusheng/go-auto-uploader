package danmaku

import (
	"encoding/binary"
	"errors"
)

// wireField 表示一个解码后的 Protobuf wire 字段（零外部依赖，支持抖音弹幕二进制包解包）。
type wireField struct {
	Num     int
	Type    int
	Varint  uint64
	Bytes   []byte
	Fixed32 uint32
	Fixed64 uint64
}

var errInvalidWire = errors.New("protobuf wire format invalid")

// walkProto 顺序遍历 Protobuf 二进制消息体中的所有字段并回调 fn，遇到畸形截断包返回错误而非 panic。
func walkProto(data []byte, fn func(f wireField) error) error {
	i := 0
	n := len(data)
	for i < n {
		tag, step := binary.Uvarint(data[i:])
		if step <= 0 {
			return errInvalidWire
		}
		i += step
		fieldNum := int(tag >> 3)
		wireType := int(tag & 0x7)
		if fieldNum <= 0 {
			return errInvalidWire
		}

		f := wireField{Num: fieldNum, Type: wireType}
		switch wireType {
		case 0: // Varint
			v, s := binary.Uvarint(data[i:])
			if s <= 0 {
				return errInvalidWire
			}
			i += s
			f.Varint = v
		case 1: // 64-bit
			if i+8 > n {
				return errInvalidWire
			}
			f.Fixed64 = binary.LittleEndian.Uint64(data[i : i+8])
			i += 8
		case 2: // Length-delimited
			l, s := binary.Uvarint(data[i:])
			if s <= 0 || l > uint64(n-i-s) {
				return errInvalidWire
			}
			i += s
			f.Bytes = data[i : i+int(l)]
			i += int(l)
		case 5: // 32-bit
			if i+4 > n {
				return errInvalidWire
			}
			f.Fixed32 = binary.LittleEndian.Uint32(data[i : i+4])
			i += 4
		default:
			return errInvalidWire
		}

		if err := fn(f); err != nil {
			return err
		}
	}
	return nil
}

// 下面三个轻量编码辅助仅用于单元测试构造真实 Protobuf 样本包。
func appendProtoVarint(dst []byte, fieldNum int, v uint64) []byte {
	dst = binary.AppendUvarint(dst, uint64(fieldNum<<3)|0)
	return binary.AppendUvarint(dst, v)
}

func appendProtoBytes(dst []byte, fieldNum int, b []byte) []byte {
	dst = binary.AppendUvarint(dst, uint64(fieldNum<<3)|2)
	dst = binary.AppendUvarint(dst, uint64(len(b)))
	return append(dst, b...)
}

func appendProtoString(dst []byte, fieldNum int, s string) []byte {
	return appendProtoBytes(dst, fieldNum, []byte(s))
}
