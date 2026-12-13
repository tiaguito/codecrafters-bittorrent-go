package metainfo

import (
	"bytes"
	"crypto/sha1"
	"fmt"
	"os"

	infohash "github.com/codecrafters-io/bittorrent-starter-go/internal/types"
	"github.com/jackpal/bencode-go"
)

type Info struct {
	Length      int    `bencode:"length"`
	Name        string `bencode:"name"`
	PieceLength int    `bencode:"piece length"`
	Pieces      string `bencode:"pieces"`
}

func (info *Info) BuildFromPath(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("failed to open file: %s", err)
	}

	info = &Info{}
	if err = bencode.Unmarshal(file, &info); err != nil {
		return err
	}
	return nil
}

func (i *Info) SplitPieceHashes() ([]infohash.T, error) {
	buf := []byte(i.Pieces)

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

func (i *Info) Hash() (infohash.T, error) {
	var buf bytes.Buffer
	err := bencode.Marshal(&buf, *i)
	if err != nil {
		return infohash.T{}, err
	}
	h := sha1.Sum(buf.Bytes())
	return h, nil
>>>>>>> 0550413 (Refactoring)
}
