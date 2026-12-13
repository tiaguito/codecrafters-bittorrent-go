package torrentfile

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/codecrafters-io/bittorrent-starter-go/internal/magnet"
	"github.com/codecrafters-io/bittorrent-starter-go/internal/metainfo"
	infohash "github.com/codecrafters-io/bittorrent-starter-go/internal/types"
	"github.com/jackpal/bencode-go"
)

type TorrentFile struct {
	Announce    string
	InfoHash    infohash.T
	PieceHashes []infohash.T
	PieceLength int
	Length      int
	Name        string
}

type bencodeTorrent struct {
	Announce string            `bencode:"announce"`
	Info     metainfo.MetaInfo `bencode:"info"`
}

func Open(path string) (TorrentFile, error) {
	file, err := os.Open(path)
	if err != nil {
		return TorrentFile{}, err
	}
	defer file.Close()

	bto := bencodeTorrent{}
	err = bencode.Unmarshal(file, &bto)
	if err != nil {
		return TorrentFile{}, err
	}
	return bto.toTorrentFile()
}

func Load(mg magnet.Magnet, payload io.Reader) (TorrentFile, error) {
	m, err := metainfo.Load(payload)
	if err != nil {
		return TorrentFile{}, err
	}

	hash, err := m.Hash()
	if err != nil {
		return TorrentFile{}, err
	}

	pieceHashes, err := m.SplitPieceHashes()
	if err != nil {
		return TorrentFile{}, err
	}

	t := TorrentFile{
		Announce:    mg.Trackers[0],
		InfoHash:    hash,
		PieceHashes: pieceHashes,
		PieceLength: m.PieceLength,
		Length:      m.Length,
		Name:        m.Name,
	}

	return t, err
}

func (bto *bencodeTorrent) toTorrentFile() (TorrentFile, error) {
	infoHash, err := bto.Info.Hash()
	if err != nil {
		return TorrentFile{}, err
	}
	pieceHashes, err := bto.Info.SplitPieceHashes()
	if err != nil {
		return TorrentFile{}, err
	}
	t := TorrentFile{
		Announce:    bto.Announce,
		InfoHash:    infoHash,
		PieceHashes: pieceHashes,
		PieceLength: bto.Info.PieceLength,
		Length:      bto.Info.Length,
		Name:        bto.Info.Name,
	}
	return t, nil
}

func (t TorrentFile) Info() string {
	var str []string
	str = append(str, fmt.Sprintf("Tracker URL: %s", t.Announce))
	str = append(str, fmt.Sprintf("Length: %d", t.Length))
	str = append(str, fmt.Sprintf("Info Hash: %s", t.InfoHash))
	str = append(str, fmt.Sprintf("Piece Length: %d", t.PieceLength))
	str = append(str, fmt.Sprint("Piece Hashes:"))
	for _, hash := range t.PieceHashes {
		str = append(str, fmt.Sprintf("%x", hash))
	}

	return strings.Join(str, "\n")
}

func (t TorrentFile) NumPieces() int {
	return len(t.PieceHashes)
}
