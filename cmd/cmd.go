package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"

	"github.com/codecrafters-io/bittorrent-starter-go/internal/magnet"
	"github.com/codecrafters-io/bittorrent-starter-go/internal/messages"
	"github.com/codecrafters-io/bittorrent-starter-go/internal/p2p"
	"github.com/codecrafters-io/bittorrent-starter-go/internal/peers"
	"github.com/codecrafters-io/bittorrent-starter-go/internal/torrentfile"
	"github.com/jackpal/bencode-go"
)

type Cmd struct {
	out io.Writer
}

func NewCmd(out io.Writer) *Cmd {
	if out == nil {
		out = os.Stdout
	}
	return &Cmd{out: out}
}

func (c *Cmd) Execute(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: <command> <argument>")
	}

	cmd := args[0]
	handler, ok := commandHandlers[cmd]
	if !ok {
		return fmt.Errorf("unknown command: %s", cmd)
	}

	return handler(c, args[1:])
}

var commandHandlers = map[string]func(*Cmd, []string) error{
	"decode":                decodeCommand,
	"info":                  infoCommand,
	"peers":                 peersCommand,
	"handshake":             handshakeCommand,
	"download_piece":        downloadPieceCommand,
	"download":              downloadCommand,
	"magnet_parse":          magnetParseCommand,
	"magnet_handshake":      magnetHandshakeCommand,
	"magnet_info":           magnetInfoCommand,
	"magnet_download_piece": magnetDownloadPieceCommand,
	"magnet_download":       magnetDownloadFileCommand,
}

func decodeCommand(c *Cmd, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: decode <bencoded string>")
	}

	bencodedValue := bytes.NewReader([]byte(args[0]))
	decoded, err := bencode.Decode(bencodedValue)
	if err != nil {
		return fmt.Errorf("failed to decode: %w", err)
	}

	return json.NewEncoder(c.out).Encode(decoded)
}

func infoCommand(c *Cmd, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: info <torrent file>")
	}

	tf, err := torrentfile.Open(args[0])
	if err != nil {
		return err
	}

	fmt.Fprintln(c.out, tf.Info())

	return nil
}

func peersCommand(c *Cmd, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: peers <torrent file>")
	}

	downloader, err := p2p.NewTorrentFileDownloader(args[0])
	if err != nil {
		return fmt.Errorf("failed to create dowloader: %w", err)
	}

	for _, peer := range downloader.Peers {
		fmt.Fprintln(c.out, peer)
	}

	return nil
}

func handshakeCommand(c *Cmd, args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("usage: handshake <torrent file> <peer_ip>:<peer_port>")
	}
	downloader, err := p2p.NewTorrentFileDownloader(args[0])
	if err != nil {
		return fmt.Errorf("failed to create dowloader: %w", err)
	}

	peer, err := peers.StringToPeer(args[1])
	if err != nil {
		return fmt.Errorf("invalid IP address: %w", err)
	}

	if err = downloader.CreateClient(peer, true); err != nil {
		return fmt.Errorf("failed to create client: %w", err)
	}

	downloader.Clients[peer.String()].DoHandshake()

	fmt.Fprintf(c.out, "Peer ID: %x\n", downloader.Clients[peer.String()].Handshake.PeerID)
	return nil
}

func downloadPieceCommand(c *Cmd, args []string) error {
	if len(args) != 4 {
		return fmt.Errorf("usage: download_piece -o <piece destination path> <torrent file> <piece index>")
	}

	downloader, err := p2p.NewTorrentFileDownloader(args[2])
	if err != nil {
		return fmt.Errorf("failed to create dowloader: %w", err)
	}

	for _, peer := range downloader.Peers {
		if err = downloader.CreateClient(peer, true); err != nil {
			return err
		}

		downloader.Clients[peer.String()].DoHandshake()
		downloader.Clients[peer.String()].ReadBitfield()

		pieceIndex, err := strconv.Atoi(args[3])
		if err != nil {
			return fmt.Errorf("failed to convert index: %w", err)
		}

		if downloader.Clients[peer.String()].Bitfield.HasPiece(pieceIndex) {
			if err = downloader.DownloadPiece(pieceIndex, downloader.Clients[peer.String()]); err != nil {
				return err
			}
			// save piece to file
			file, err := os.Create(args[1])
			if err != nil {
				return fmt.Errorf("failed to create file: %w", err)
			}
			defer file.Close()

			_, err = file.Write(downloader.PieceManager.Pieces[pieceIndex].AssembleData())
			if err != nil {
				return fmt.Errorf("failed to write data to file: %w", err)
			}
			fmt.Printf("Downloaded piece #%d successfully.\n", pieceIndex)
			break
		}
	}

	return nil
}

func downloadCommand(c *Cmd, args []string) error {
	if len(args) != 3 {
		return fmt.Errorf("usage: download -o <destination path> <torrent file>")
	}

	downloader, err := p2p.NewTorrentFileDownloader(args[2])
	if err != nil {
		return fmt.Errorf("failed to create dowloader: %w", err)
	}

	for _, peer := range downloader.Peers {
		downloader.CreateClient(peer, true)
	}

	downloader.DownloadFile()

	// save the piece to a file
	file, err := os.Create(args[1])
	if err != nil {
		return fmt.Errorf("failed to create file: %w", err)
	}
	defer file.Close()

	var fullData []byte
	for i := range downloader.PieceManager.Pieces {
		fullData = append(fullData, downloader.PieceManager.Pieces[i].AssembleData()...)
	}
	_, err = file.Write(fullData)
	if err != nil {
		return fmt.Errorf("failed to write data to file: %w", err)
	}

	return nil
}

func magnetParseCommand(c *Cmd, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: magnet_parse <magnet-link>")
	}

	downloader, err := p2p.NewMagnetLinkDownloader(args[0])
	if err != nil {
		return err
	}

	fmt.Fprint(c.out, downloader.Magnet)

	return nil
}

func magnetHandshakeCommand(c *Cmd, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: magnet_handshake <magnet-link>")
	}

	downloader, err := p2p.NewMagnetLinkDownloader(args[0])
	if err != nil {
		return err
	}

	if err := downloader.CreateClient(downloader.Peers[0], true); err != nil {
		return err
	}

	clt := downloader.Clients[downloader.Peers[0].String()]

	if err := clt.DoHandshake(); err != nil {
		return err
	}

	fmt.Fprintf(c.out, "Peer ID: %x\n", clt.Handshake.PeerID)

	// haven't sent bitfield message yet
	// codecrafters told me to ignore it, and so I did
	if err := clt.ReadBitfield(); err != nil {
		return err
	}

	// not having logic to check if peer supports extensions
	// I should add that later on
	// can't be naive

	// sending extension handshake message
	dict := make(map[string]map[string]uint8)
	dict["m"] = map[string]uint8{
		"ut_metadata": uint8(1),
	}

	var bencodedDict bytes.Buffer

	if err := bencode.Marshal(&bencodedDict, dict); err != nil {
		return err
	}

	msg := &messages.Message{
		ID:      messages.MsgExtended,
		Payload: []byte{0},
	}

	msg.Payload = append(msg.Payload, bencodedDict.Bytes()...)

	if _, err = clt.Conn.Write(msg.Serialize()); err != nil {
		return err
	}

	resp, err := clt.Read()
	if err != nil {
		return err
	}

	if resp == nil {
		return fmt.Errorf("expected extension handshake but got %s", resp)
	}

	if resp.ID != messages.MsgExtended {
		return fmt.Errorf("expected extension handshake but got ID %d", resp.ID)
	}

	bencodedValue := bytes.NewReader(resp.Payload[1:])
	respHandshake := &magnet.ExtendedHandshake{}
	if err := bencode.Unmarshal(bencodedValue, respHandshake); err != nil {
		return err
	}

	fmt.Printf("Peer Metadata Extension ID: %v\n", respHandshake.M["ut_metadata"])

	return nil
}

func magnetInfoCommand(c *Cmd, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: magnet_info <magnet-link>")
	}

	downloader, err := p2p.NewMagnetLinkDownloader(args[0])
	if err != nil {
		return err
	}

	if err := downloader.CreateClient(downloader.Peers[0], true); err != nil {
		return err
	}

	clt := downloader.Clients[downloader.Peers[0].String()]

	if err := clt.DoHandshake(); err != nil {
		return err
	}

	if err := clt.ReadBitfield(); err != nil {
		return err
	}

	dict := make(map[string]map[string]uint8)
	dict["m"] = map[string]uint8{
		"ut_metadata": uint8(1),
	}

	var bencodedDict bytes.Buffer

	if err := bencode.Marshal(&bencodedDict, dict); err != nil {
		return err
	}

	msg := &messages.Message{
		ID:      messages.MsgExtended,
		Payload: []byte{0},
	}

	msg.Payload = append(msg.Payload, bencodedDict.Bytes()...)

	if _, err = clt.Conn.Write(msg.Serialize()); err != nil {
		return err
	}

	resp, err := clt.Read()
	if err != nil {
		return err
	}

	if resp == nil {
		return fmt.Errorf("expected extension handshake but got %s", resp)
	}

	if resp.ID != messages.MsgExtended {
		return fmt.Errorf("expected extension handshake but got ID %d", resp.ID)
	}

	bencodedValue := bytes.NewReader(resp.Payload[1:])
	respHandshake := &magnet.ExtendedHandshake{}
	if err := bencode.Unmarshal(bencodedValue, respHandshake); err != nil {
		return err
	}

	metadata_extension_id := respHandshake.M["ut_metadata"]

	msg = &messages.Message{
		ID:      messages.MsgExtended,
		Payload: []byte{byte(metadata_extension_id)},
	}

	reqDict := make(map[string]int)
	reqDict["msg_type"] = 0
	reqDict["piece"] = 0

	var bencodedReqDict bytes.Buffer

	if err := bencode.Marshal(&bencodedReqDict, reqDict); err != nil {
		return err
	}

	msg.Payload = append(msg.Payload, bencodedReqDict.Bytes()...)

	if _, err = clt.Conn.Write(msg.Serialize()); err != nil {
		return err
	}

	resp, err = clt.Read()
	if err != nil {
		return err
	}

	if resp == nil {
		return fmt.Errorf("expected extension message response but got %s", resp)
	}

	if resp.ID != messages.MsgExtended {
		return fmt.Errorf("exptected extension message response but got %d", resp.ID)
	}

	payload := resp.Payload[1:]

	var bencodedDictResp messages.ExtendedMetadataRequestMsg
	if err := bencode.Unmarshal(bytes.NewReader(payload), &bencodedDictResp); err != nil {
		return fmt.Errorf("error unmarshalling bencode: %s", err)
	}

	if bencodedDictResp.Type != messages.DataMetadataExtensionMsgType {
		return fmt.Errorf("expected data type extension message but got %d", bencodedDictResp.Type)
	}

	begin := len(payload) - bencodedDictResp.PieceSize()
	if begin < 0 || begin >= len(resp.Payload) {
		return fmt.Errorf("data has bad offset in payload: %d", begin)
	}

	t, err := torrentfile.Load(*downloader.Magnet, bytes.NewReader(payload[begin:]))
	if err != nil {
		return fmt.Errorf("error generating a .torrent file: %s", err)
	}

	fmt.Fprintln(c.out, t.Info())

	return nil
}

func magnetDownloadPieceCommand(c *Cmd, args []string) error {
	if len(args) != 4 {
		return fmt.Errorf("usage: magnet_download_piece -o <piece destination path> <magnet file> <piece index>")
	}

	fmt.Println("Creating downloader")
	downloader, err := p2p.NewMagnetLinkDownloader(args[2])
	if err != nil {
		return err
	}

	for _, peer := range downloader.Peers {
		if err := downloader.CreateClient(peer, true); err != nil {
			return err
		}
		clt := downloader.Clients[peer.String()]

		if err := clt.DoHandshake(); err != nil {
			return err
		}

		if err := clt.ReadBitfield(); err != nil {
			return err
		}

		fmt.Println("Getting piece index")
		pieceIndex, err := strconv.Atoi(args[3])
		fmt.Println("Piece", pieceIndex)

		if clt.Bitfield.HasPiece(pieceIndex) {
			dict := make(map[string]map[string]uint8)
			dict["m"] = map[string]uint8{
				"ut_metadata": uint8(1),
			}

			var bencodedDict bytes.Buffer

			if err := bencode.Marshal(&bencodedDict, dict); err != nil {
				return err
			}

			msg := &messages.Message{
				ID:      messages.MsgExtended,
				Payload: []byte{0},
			}

			msg.Payload = append(msg.Payload, bencodedDict.Bytes()...)

			if _, err = clt.Conn.Write(msg.Serialize()); err != nil {
				return err
			}

			resp, err := clt.Read()
			if err != nil {
				return err
			}

			if resp == nil {
				return fmt.Errorf("expected extension handshake but got %s", resp)
			}

			if resp.ID != messages.MsgExtended {
				return fmt.Errorf("expected extension handshake but got ID %d", resp.ID)
			}

			bencodedValue := bytes.NewReader(resp.Payload[1:])
			respHandshake := &magnet.ExtendedHandshake{}
			if err := bencode.Unmarshal(bencodedValue, respHandshake); err != nil {
				return err
			}

			metadata_extension_id := respHandshake.M["ut_metadata"]

			msg = &messages.Message{
				ID:      messages.MsgExtended,
				Payload: []byte{byte(metadata_extension_id)},
			}

			reqDict := make(map[string]int)
			reqDict["msg_type"] = 0
			reqDict["piece"] = pieceIndex

			var bencodedReqDict bytes.Buffer

			if err := bencode.Marshal(&bencodedReqDict, reqDict); err != nil {
				return err
			}

			msg.Payload = append(msg.Payload, bencodedReqDict.Bytes()...)

			if _, err = clt.Conn.Write(msg.Serialize()); err != nil {
				return err
			}

			resp, err = clt.Read()
			if err != nil {
				return err
			}

			if resp == nil {
				return fmt.Errorf("expected extension message response but got %s", resp)
			}

			if resp.ID != messages.MsgExtended {
				return fmt.Errorf("exptected extension message response but got %d", resp.ID)
			}

			payload := resp.Payload[1:]

			var bencodedDictResp messages.ExtendedMetadataRequestMsg
			if err := bencode.Unmarshal(bytes.NewReader(payload), &bencodedDictResp); err != nil {
				return fmt.Errorf("error unmarshalling bencode: %s", err)
			}

			if bencodedDictResp.Type != messages.DataMetadataExtensionMsgType {
				return fmt.Errorf("expected data type extension message but got %d", bencodedDictResp.Type)
			}

			begin := len(payload) - bencodedDictResp.PieceSize()
			if begin < 0 || begin >= len(resp.Payload) {
				return fmt.Errorf("data has bad offset in payload: %d", begin)
			}

			t, err := torrentfile.Load(*downloader.Magnet, bytes.NewReader(payload[begin:]))
			if err != nil {
				return fmt.Errorf("error generating a .torrent file: %s", err)
			}

			downloader.File = &t
			downloader.PieceManager = p2p.NewPieceManager(t)

			if err = downloader.DownloadPiece(pieceIndex, clt); err != nil {
				return err
			}
			// save piece to file
			file, err := os.Create(args[1])
			if err != nil {
				return fmt.Errorf("failed to create file: %w", err)
			}
			defer file.Close()

			_, err = file.Write(downloader.PieceManager.Pieces[pieceIndex].AssembleData())
			if err != nil {
				return fmt.Errorf("failed to write data to file: %w", err)
			}
			fmt.Printf("Downloaded piece #%d successfully.\n", pieceIndex)
			break
		}
	}

	return nil
}

func magnetDownloadFileCommand(c *Cmd, args []string) error {
	if len(args) != 3 {
		return fmt.Errorf("usage: download -o <destination path> <torrent file>")
	}

	fmt.Println("Creating downloader")
	downloader, err := p2p.NewMagnetLinkDownloader(args[2])
	if err != nil {
		return err
	}

	for _, peer := range downloader.Peers {
		if err := downloader.CreateClient(peer, true); err != nil {
			return err
		}
	}

	clt := downloader.Clients[downloader.Peers[0].String()]

	if err := clt.DoHandshake(); err != nil {
		return err
	}

	if err := clt.ReadBitfield(); err != nil {
		return err
	}

	dict := make(map[string]map[string]uint8)
	dict["m"] = map[string]uint8{
		"ut_metadata": uint8(1),
	}

	var bencodedDict bytes.Buffer

	if err := bencode.Marshal(&bencodedDict, dict); err != nil {
		return err
	}

	msg := &messages.Message{
		ID:      messages.MsgExtended,
		Payload: []byte{0},
	}

	msg.Payload = append(msg.Payload, bencodedDict.Bytes()...)

	if _, err = clt.Conn.Write(msg.Serialize()); err != nil {
		return err
	}

	resp, err := clt.Read()
	if err != nil {
		return err
	}

	if resp == nil {
		return fmt.Errorf("expected extension handshake but got %s", resp)
	}

	if resp.ID != messages.MsgExtended {
		return fmt.Errorf("expected extension handshake but got ID %d", resp.ID)
	}

	bencodedValue := bytes.NewReader(resp.Payload[1:])
	respHandshake := &magnet.ExtendedHandshake{}
	if err := bencode.Unmarshal(bencodedValue, respHandshake); err != nil {
		return err
	}

	metadata_extension_id := respHandshake.M["ut_metadata"]

	msg = &messages.Message{
		ID:      messages.MsgExtended,
		Payload: []byte{byte(metadata_extension_id)},
	}

	reqDict := make(map[string]int)
	reqDict["msg_type"] = 0
	reqDict["piece"] = 0

	var bencodedReqDict bytes.Buffer

	if err := bencode.Marshal(&bencodedReqDict, reqDict); err != nil {
		return err
	}

	msg.Payload = append(msg.Payload, bencodedReqDict.Bytes()...)

	if _, err = clt.Conn.Write(msg.Serialize()); err != nil {
		return err
	}

	resp, err = clt.Read()
	if err != nil {
		return err
	}

	if resp == nil {
		return fmt.Errorf("expected extension message response but got %s", resp)
	}

	if resp.ID != messages.MsgExtended {
		return fmt.Errorf("exptected extension message response but got %d", resp.ID)
	}

	payload := resp.Payload[1:]

	var bencodedDictResp messages.ExtendedMetadataRequestMsg
	if err := bencode.Unmarshal(bytes.NewReader(payload), &bencodedDictResp); err != nil {
		return fmt.Errorf("error unmarshalling bencode: %s", err)
	}

	if bencodedDictResp.Type != messages.DataMetadataExtensionMsgType {
		return fmt.Errorf("expected data type extension message but got %d", bencodedDictResp.Type)
	}

	begin := len(payload) - bencodedDictResp.PieceSize()
	if begin < 0 || begin >= len(resp.Payload) {
		return fmt.Errorf("data has bad offset in payload: %d", begin)
	}

	t, err := torrentfile.Load(*downloader.Magnet, bytes.NewReader(payload[begin:]))
	if err != nil {
		return fmt.Errorf("error generating a .torrent file: %s", err)
	}

	downloader.File = &t
	downloader.PieceManager = p2p.NewPieceManager(t)

	fmt.Println(t.Info())

	downloader.DownloadFile()

	// save piece to file
	fmt.Println("Creating file")
	file, err := os.Create(args[1])
	if err != nil {
		return fmt.Errorf("failed to create file: %w", err)
	}
	defer file.Close()

	var fullData []byte
	for i := range downloader.PieceManager.Pieces {
		fullData = append(fullData, downloader.PieceManager.Pieces[i].AssembleData()...)
	}
	fmt.Println("Size of what was assembled:", len(fullData))
	n, err := file.Write(fullData)
	if err != nil {
		return fmt.Errorf("failed to write data to file: %w", err)
	}

	fmt.Println("Number of bytes written to file:", n)

	return nil
}
