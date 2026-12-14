package p2p

import (
	"fmt"
	"sync"

	"github.com/codecrafters-io/bittorrent-starter-go/internal/client"
	"github.com/codecrafters-io/bittorrent-starter-go/internal/magnet"
	"github.com/codecrafters-io/bittorrent-starter-go/internal/messages"
	"github.com/codecrafters-io/bittorrent-starter-go/internal/peers"
	"github.com/codecrafters-io/bittorrent-starter-go/internal/torrentfile"
	"github.com/codecrafters-io/bittorrent-starter-go/internal/tracker"
)

type Downloader struct {
	PeerID       [20]byte
	Peers        []peers.Peer
	File         *torrentfile.TorrentFile
	Magnet       *magnet.Magnet
	PieceManager *PieceManager
	Clients      map[string]*client.Client
	mu           sync.Mutex
}

func NewTorrentFileDownloader(path string) (*Downloader, error) {
	tf, err := torrentfile.Open(path)
	if err != nil {
		return nil, err
	}

	peerID, err := tracker.GeneratePeerID()
	if err != nil {
		return nil, err
	}

	peers, err := tracker.DiscoverPeers(tf.Announce, peerID, tf.InfoHash, tf.Length)
	if err != nil {
		return nil, err
	}

	downloader := &Downloader{
		PeerID:       peerID,
		Peers:        peers,
		PieceManager: NewPieceManager(tf),
		File:         &tf,
		Clients:      make(map[string]*client.Client),
	}

	return downloader, nil
}

func NewMagnetLinkDownloader(path string) (*Downloader, error) {
	magnet, err := magnet.Open(path)
	if err != nil {
		return nil, err
	}

	peerID, err := tracker.GeneratePeerID()
	if err != nil {
		return nil, err
	}

	peers, err := tracker.DiscoverPeers(magnet.Trackers[0], peerID, magnet.InfoHash, 1)
	if err != nil {
		return nil, err
	}

	downloader := &Downloader{
		PeerID:  peerID,
		Peers:   peers,
		Magnet:  &magnet,
		Clients: make(map[string]*client.Client),
	}

	return downloader, nil
}

func (d *Downloader) CreateClient(peer peers.Peer, extensionsEnabled bool) error {
	if d.File != nil && d.Magnet != nil {
		return fmt.Errorf("application only supports two download types")
	}

	var c *client.Client
	var err error

	if d.File != nil {
		c, err = client.New(peer, d.PeerID, d.File.InfoHash, extensionsEnabled)
	} else if d.Magnet != nil {
		c, err = client.New(peer, d.PeerID, d.Magnet.InfoHash, extensionsEnabled)
	}

	if err != nil {
		return err
	}

	d.Clients[peer.String()] = c
	return nil
}

func (d *Downloader) DownloadPiece(pieceIndex int, client *client.Client) error {
	// 2. send interested
	if !client.Interested {
		if err := client.SendInterested(); err != nil {
			return fmt.Errorf("failed to send interested: %w", err)
		}
		client.Interested = true
	}

	// 3. send unchoke
	if client.Choked {
		if err := client.SendUnchoke(); err != nil {
			return fmt.Errorf("failed to receive unchoke: %w", err)
		}
		m, err := client.Read()
		if err != nil {
			return fmt.Errorf("failed to receive unchoke: %w", err)
		}

		if m == nil {
			return fmt.Errorf("expected unchoke but got %s", m)
		}

		if m.ID != messages.MsgUnchoke {
			return fmt.Errorf("expected unchoke but got ID %d", m.ID)
		}

		client.Choked = false
	}

	piece := d.PieceManager.Pieces[pieceIndex]
	piece.State = PieceStatePending
	// 4.2 send a request message for each block
	// 5. Wait for piece message for each requested block
	data := make([]byte, piece.Length)

	for blockIdx, block := range piece.Blocks {
		// fmt.Printf("sending request to %s to download block from piece %d\n", client.Conn.RemoteAddr().String(), pieceIndex)
		if err := client.SendRequest(pieceIndex, block.Begin, block.Length); err != nil {
			piece.State = PieceStateNone
			return fmt.Errorf("failed to send request: %w", err)
		}

		// fmt.Printf("reading response from %s\n", client.Conn.RemoteAddr().String())
		m, err := client.Read()
		if err != nil {
			piece.State = PieceStateNone
			return fmt.Errorf("failed to receive response: %w", err)
		}

		switch m.ID {
		case messages.MsgUnchoke:
			client.Choked = false
		case messages.MsgChoke:
			client.Choked = true
		case messages.MsgHave:
			index, err := messages.ParseHave(m)
			if err != nil {
				return err
			}
			client.Bitfield.SetPiece(index)
		case messages.MsgPiece:
			// fmt.Printf("parsing block received from %s\n", client.Conn.RemoteAddr().String())
			_, err = messages.ParsePiece(pieceIndex, data, m)
			if err != nil {
				piece.State = PieceStateNone
				return fmt.Errorf("error parsing block #%d: %w", blockIdx, err)
			}
			piece.Downloaded += block.Length
			block.Data = data[block.Begin : block.Begin+block.Length]
		}
	}

	d.PieceManager.Pieces[pieceIndex].State = PieceStateComplete

	if !d.PieceManager.Pieces[pieceIndex].Verify() {
		return fmt.Errorf("piece received has different value to piece hash in torrent file")
	}

	return nil
}

func (d *Downloader) DownloadFile() {
	fmt.Printf("# pieces to download: %d\n", d.File.NumPieces())
	fmt.Printf("# of available peers: %d\n", len(d.Peers))

	results := make(chan int)
	workQueue := make(chan int, len(d.PieceManager.Missing))

	for i := range d.PieceManager.Missing {
		workQueue <- i
	}

	// I'm assuming all pieces will be downloaded with no problem
	// whatsoever
	fmt.Println("Starting download worker")
	for _, peer := range d.Peers {
		go d.startDownloadWorker(peer, workQueue, results)
	}

	donePieces := 0

	for donePieces < d.File.NumPieces() {
		idx := <-results
		fmt.Printf("Received piece #%d\n", idx)
		donePieces++
	}

	fmt.Println("Download Complete!")
}

func (d *Downloader) startDownloadWorker(peer peers.Peer, workQueue chan int, results chan int) {
	client := d.Clients[peer.String()]
	client.DoHandshake()
	client.ReadBitfield()

	fmt.Printf("Started connection with peer %s\n", peer)

	for idx := range workQueue {
		d.PieceManager.mu.RLock()
		d.PieceManager.Missing[idx] = false
		d.PieceManager.Pieces[idx].State = PieceStatePending
		d.PieceManager.InProgress[idx] = true
		d.PieceManager.mu.RUnlock()

		fmt.Printf("Attempting to download piece %d from %s\n", idx, peer.String())
		err := d.DownloadPiece(idx, client)
		if err != nil {
			fmt.Errorf("failed to download piece %d: %w", idx, err)
			delete(d.PieceManager.InProgress, idx)
			d.PieceManager.Missing[idx] = true
			workQueue <- idx
		} else {
			fmt.Printf("Downloaded piece %d\n", idx)

			d.PieceManager.mu.RLock()
			d.PieceManager.Pieces[idx].State = PieceStateComplete
			d.PieceManager.InProgress[idx] = false
			d.PieceManager.Downloaded[idx] = true
			d.PieceManager.mu.RUnlock()

			results <- idx
		}
	}
}
