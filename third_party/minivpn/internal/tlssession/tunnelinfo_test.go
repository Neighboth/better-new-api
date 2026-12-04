package tlssession

import "testing"

func TestNewTunnelInfoFromPushedOptionsTracksPeerID(t *testing.T) {
	withPeerID := newTunnelInfoFromPushedOptions(remoteOptions{
		"ifconfig": {"10.0.0.2", "10.0.0.1"},
		"peer-id":  {"7"},
	})
	if !withPeerID.UsePeerID {
		t.Fatal("UsePeerID = false, want true when the server pushes peer-id")
	}
	if withPeerID.PeerID != 7 {
		t.Fatalf("PeerID = %d, want 7", withPeerID.PeerID)
	}

	withoutPeerID := newTunnelInfoFromPushedOptions(remoteOptions{
		"ifconfig": {"10.0.0.2", "10.0.0.1"},
	})
	if withoutPeerID.UsePeerID {
		t.Fatal("UsePeerID = true, want false when the server does not push peer-id")
	}
}
