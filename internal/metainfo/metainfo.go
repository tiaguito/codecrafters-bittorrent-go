package metainfo

import (
	"bytes"
	"crypto/sha1"
	"fmt"
	"io"
	"strings"

	infohash "github.com/codecrafters-io/bittorrent-starter-go/internal/types"
	"github.com/jackpal/bencode-go"
)

type MetaInfo struct {
	Length      int    `bencode:"length"`
	Name        string `bencode:"name"`
	PieceLength int    `bencode:"piece length"`
	Pieces      string `bencode:"pieces"`
}

func Load(payload io.Reader) (MetaInfo, error) {
	m := MetaInfo{}

	if err := bencode.Unmarshal(payload, &m); err != nil {
		return MetaInfo{}, fmt.Errorf("error unmarshalling bencode stream")
	}

	return m, nil
}

func (m *MetaInfo) Hash() (infohash.T, error) {
	var buf bytes.Buffer
	err := bencode.Marshal(&buf, *m)
	if err != nil {
		return infohash.T{}, err
	}
	h := sha1.Sum(buf.Bytes())
	return h, nil
}

func (m *MetaInfo) SplitPieceHashes() ([]infohash.T, error) {
	buf := []byte(m.Pieces)

	if len(buf)%infohash.Size != 0 {
		return nil, fmt.Errorf("received malformed pieces of length %d", len(buf))
	}
	numHashes := len(buf) / infohash.Size
	hashes := make([]infohash.T, numHashes)

	for i := 0; i < numHashes; i++ {
		copy(hashes[i][:], buf[i*infohash.Size:(i+1)*infohash.Size])
	}
	return hashes, nil
}

func (m MetaInfo) String() string {
	var str []string
	str = append(str, fmt.Sprintf("Piece Length: %d", m.PieceLength))
	pieceHashes, _ := m.SplitPieceHashes()
	str = append(str, fmt.Sprintln("Piece Hashes: "))
	for pieceHash := range pieceHashes {
		str = append(str, fmt.Sprintln(pieceHash))
	}
	str = append(str, fmt.Sprintf("Name: %s", m.Name))
	str = append(str, fmt.Sprintf("Length: %d", m.Length))

	return strings.Join(str, "\n")
}
