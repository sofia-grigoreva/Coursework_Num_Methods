package main

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"

	"yorkvp/cmd/algorithms"
)

const datasetDir = "YorkUrbanDB"

type matElement struct {
	kind uint32
	data []byte
}

type matMatrix struct {
	rows, columns int
	values        matElement
}

func matElements(data []byte, order binary.ByteOrder) ([]matElement, error) {
	var elements []matElement
	for len(data) > 0 {
		if len(data) < 8 {
			return nil, fmt.Errorf("неполный элемент MAT")
		}
		kind := order.Uint32(data)
		if kind>>16 != 0 {
			shortKind, size := uint32(order.Uint16(data)), int(order.Uint16(data[2:]))
			if size < 1 || size > 4 || shortKind == 0 {
				return nil, fmt.Errorf("недопустимый короткий элемент MAT")
			}
			elements = append(elements, matElement{shortKind, data[4 : 4+size]})
			data = data[8:]
			continue
		}
		size := int(order.Uint32(data[4:]))
		padded := size
		if kind != 15 {
			padded = (size + 7) &^ 7
		}
		if padded > len(data)-8 {
			return nil, fmt.Errorf("размер элемента MAT превышает остаток файла")
		}
		elements = append(elements, matElement{kind, data[8 : 8+size]})
		data = data[8+padded:]
	}
	return elements, nil
}

func readMAT(path string) (map[string]matMatrix, binary.ByteOrder, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	if len(data) < 128 {
		return nil, nil, fmt.Errorf("%s: неполный заголовок MAT v5", path)
	}
	var order binary.ByteOrder
	switch string(data[126:128]) {
	case "IM":
		order = binary.LittleEndian
	case "MI":
		order = binary.BigEndian
	default:
		return nil, nil, fmt.Errorf("%s: неверный порядок байт MAT", path)
	}
	top, err := matElements(data[128:], order)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	result := make(map[string]matMatrix)
	for _, element := range top {
		if element.kind == 15 {
			reader, err := zlib.NewReader(bytes.NewReader(element.data))
			if err != nil {
				return nil, nil, fmt.Errorf("%s: %w", path, err)
			}
			raw, readErr := io.ReadAll(reader)
			reader.Close()
			if readErr != nil {
				return nil, nil, fmt.Errorf("%s: %w", path, readErr)
			}
			inner, err := matElements(raw, order)
			if err != nil || len(inner) != 1 {
				return nil, nil, fmt.Errorf("%s: ожидается одна сжатая матрица", path)
			}
			element = inner[0]
		}
		if element.kind != 14 {
			continue
		}
		fields, err := matElements(element.data, order)
		if err != nil || len(fields) < 4 || len(fields[1].data) < 8 {
			return nil, nil, fmt.Errorf("%s: неверная структура матрицы", path)
		}
		dim := fields[1].data
		result[string(fields[2].data)] = matMatrix{
			int(order.Uint32(dim)), int(order.Uint32(dim[4:])), fields[3],
		}
	}
	return result, order, nil
}

func matDoubles(m matMatrix, order binary.ByteOrder, count int) ([]float64, bool) {
	if m.values.kind != 9 || m.rows*m.columns != count || len(m.values.data) != 8*count {
		return nil, false
	}
	values := make([]float64, count)
	for i := range values {
		values[i] = math.Float64frombits(order.Uint64(m.values.data[8*i:]))
		if math.IsNaN(values[i]) || math.IsInf(values[i], 0) {
			return nil, false
		}
	}
	return values, true
}

func readCalibration() (algorithms.Mat3, error) {
	path := filepath.Join(datasetDir, "cameraParameters.mat")
	matrices, order, err := readMAT(path)
	if err != nil {
		return algorithms.Mat3{}, err
	}
	focal, focalOK := matDoubles(matrices["focal"], order, 1)
	pixelSize, pixelOK := matDoubles(matrices["pixelSize"], order, 1)
	pp, ppOK := matDoubles(matrices["pp"], order, 2)
	if !focalOK || !pixelOK || !ppOK || focal[0] <= 0 || pixelSize[0] <= 0 {
		return algorithms.Mat3{}, fmt.Errorf("%s: отсутствуют корректные focal, pixelSize или pp", path)
	}
	f := focal[0] / pixelSize[0]
	return algorithms.Mat3{{f, 0, pp[0] - 1}, {0, f, pp[1] - 1}, {0, 0, 1}}, nil
}

func readReference(imageID string) (algorithms.Mat3, error) {
	path := filepath.Join(datasetDir, imageID, imageID+"GroundTruthVP_Orthogonal_CamParams.mat")
	matrices, order, err := readMAT(path)
	if err != nil {
		return algorithms.Mat3{}, err
	}
	m := matrices["vp_orthogonal"]
	values, ok := matDoubles(m, order, 9)
	if !ok || m.rows != 3 || m.columns != 3 {
		return algorithms.Mat3{}, fmt.Errorf("%s: ожидается матрица vp_orthogonal размера 3×3", path)
	}
	var RStar algorithms.Mat3
	for j := range RStar {
		RStar.SetColumn(j, algorithms.Vec3{values[3*j], -values[3*j+1], values[3*j+2]})
	}
	if math.Abs(RStar.Det()) < 0.99 {
		return algorithms.Mat3{}, fmt.Errorf("%s: эталонные направления не образуют ортогональный базис", path)
	}
	if RStar.Det() < 0 {
		RStar.SetColumn(2, algorithms.Scale(RStar.Column(2), -1))
	}
	return RStar, nil
}

func listImages() ([]string, error) {
	entries, err := os.ReadDir(datasetDir)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, 102)
	for _, entry := range entries {
		if entry.IsDir() {
			ids = append(ids, entry.Name())
		}
	}
	if len(ids) != 102 {
		return nil, fmt.Errorf("%s: найдено изображений %d, ожидается 102", datasetDir, len(ids))
	}
	return ids, nil
}
