// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build minecraft

package app

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/NightDragon1/rconductor/internal/logtest"
)

// The Java runtime each pinned server JAR asks for, by MINECRAFT_VERSION
// (scripts/minecraft-server.sh); empty is the current version.
var javaImages = map[string]string{
	"":       "eclipse-temurin:25-jre@sha256:ecdc0adb37bde1a281c4d245a3cd535004b1fc8322d560f5b09463b248c81df0",
	"26.3":   "eclipse-temurin:25-jre@sha256:ecdc0adb37bde1a281c4d245a3cd535004b1fc8322d560f5b09463b248c81df0",
	"1.21.5": "eclipse-temurin:21-jre@sha256:29a28010cbba870b62ada5c495c258393aef8476c9ba886059de4901024bbd6b",
	"1.7.10": "eclipse-temurin:8-jre@sha256:cba57bb506447fab0e462a01b9ef71b511a0c5cd182c5b05834702daa23cebff",
}

const serverProperties = `enable-rcon=true
rcon.port=25575
rcon.password=rconpw
online-mode=false
level-type=minecraft\:flat
generate-structures=false
spawn-protection=0
view-distance=2
simulation-distance=2
`

// startMinecraft runs the server JAR named by RCD_MINECRAFT_JAR and returns
// the address of its RCON port.
func startMinecraft(t *testing.T) string {
	t.Helper()
	addr, _ := startMinecraftGame(t)
	return addr
}

// startMinecraftGame is startMinecraft that also returns the address of the
// game port, for a player.
func startMinecraftGame(t *testing.T) (rconAddr, gameAddr string) {
	t.Helper()
	javaImage, ok := javaImages[os.Getenv("MINECRAFT_VERSION")]
	if !ok {
		t.Fatalf("no Java image for MINECRAFT_VERSION %q", os.Getenv("MINECRAFT_VERSION"))
	}
	props := serverProperties
	if os.Getenv("MINECRAFT_VERSION") == "1.7.10" {
		props += "level-type=FLAT\n" // the last value of a key counts
	}
	jar := os.Getenv("RCD_MINECRAFT_JAR")
	if jar == "" {
		t.Fatal("RCD_MINECRAFT_JAR is not set; scripts/minecraft-server.sh DIR fetches the JAR")
	}
	if os.Getenv("MINECRAFT_ACCEPT_EULA") != "true" {
		t.Fatal("the Minecraft EULA (https://aka.ms/MinecraftEULA) is not accepted; set MINECRAFT_ACCEPT_EULA=true")
	}
	ctx := context.Background()
	ctr, err := testcontainers.Run(ctx, javaImage,
		testcontainers.WithExposedPorts("25575/tcp", "25565/tcp"),
		testcontainers.WithFiles(
			testcontainers.ContainerFile{HostFilePath: jar, ContainerFilePath: "/srv/server.jar", FileMode: 0o644},
			testcontainers.ContainerFile{Reader: strings.NewReader(props), ContainerFilePath: "/srv/server.properties", FileMode: 0o644},
			// Accepted through MINECRAFT_ACCEPT_EULA above.
			testcontainers.ContainerFile{Reader: strings.NewReader("eula=true\n"), ContainerFilePath: "/srv/eula.txt", FileMode: 0o644},
		),
		testcontainers.WithConfigModifier(func(c *container.Config) { c.WorkingDir = "/srv" }),
		testcontainers.WithCmd("java", "-Xmx1G", "-jar", "server.jar", "--nogui"),
		testcontainers.WithWaitStrategyAndDeadline(5*time.Minute, wait.ForLog("RCON running on")),
	)
	testcontainers.CleanupContainer(t, ctr)
	if err != nil {
		t.Fatalf("start minecraft: %v", err)
	}
	host, err := ctr.Host(ctx)
	if err != nil {
		t.Fatal(err)
	}
	port, err := ctr.MappedPort(ctx, "25575/tcp")
	if err != nil {
		t.Fatal(err)
	}
	game, err := ctr.MappedPort(ctx, "25565/tcp")
	if err != nil {
		t.Fatal(err)
	}
	return net.JoinHostPort(host, port.Port()), net.JoinHostPort(host, game.Port())
}

// direct is a plain RCON client, independent of the panel's adapter: it
// sends one command and collects packets until the server is quiet. Every
// packet goes to the test log with ID, type and length (issue #104).
func direct(t *testing.T, addr, command string) string {
	t.Helper()
	out, err := directErr(addr, command, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// directErr is direct without testing.T, for use in goroutines.
func directErr(addr, command string, logf func(string, ...any)) (string, error) {
	var d net.Dialer
	conn, err := d.DialContext(context.Background(), "tcp", addr)
	if err != nil {
		return "", err
	}
	defer func() { _ = conn.Close() }()
	write := func(id, typ int32, body string) error {
		b := make([]byte, 14+len(body))
		binary.LittleEndian.PutUint32(b[0:], uint32(10+len(body))) //nolint:gosec // test commands are short
		binary.LittleEndian.PutUint32(b[4:], uint32(id))           //nolint:gosec // small constants
		binary.LittleEndian.PutUint32(b[8:], uint32(typ))          //nolint:gosec // small constants
		copy(b[12:], body)
		_, err := conn.Write(b)
		return err
	}
	read := func(quiet time.Duration) (int32, string, error) {
		_ = conn.SetReadDeadline(time.Now().Add(quiet))
		var head [12]byte
		if _, err := io.ReadFull(conn, head[:]); err != nil {
			return 0, "", err
		}
		body := make([]byte, binary.LittleEndian.Uint32(head[0:])-8)
		if _, err := io.ReadFull(conn, body); err != nil {
			return 0, "", err
		}
		id := int32(binary.LittleEndian.Uint32(head[4:]))  //nolint:gosec // packet ID
		typ := int32(binary.LittleEndian.Uint32(head[8:])) //nolint:gosec // packet type
		logf("direct %q: packet id=%d type=%d len=%d", command, id, typ, len(body))
		return id, strings.TrimRight(string(body), "\x00"), nil
	}
	if err := write(1, 3, "rconpw"); err != nil {
		return "", err
	}
	if id, _, err := read(5 * time.Second); err != nil || id != 1 {
		return "", fmt.Errorf("direct auth: %d %w", id, err)
	}
	if err := write(2, 2, command); err != nil {
		return "", err
	}
	var out strings.Builder
	for {
		id, body, err := read(2 * time.Second)
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() && out.Len() > 0 {
			return out.String(), nil
		}
		if err != nil {
			return "", fmt.Errorf("direct read: %w", err)
		}
		if id == 2 {
			out.WriteString(body)
		}
	}
}

// TestMinecraft is the walking skeleton against a real Minecraft server:
// answers are the same as a direct RCON client gets, also above 4 KB
// (PROT-001), and three users with 20 commands each share one connection
// with every answer at its sender (PROT-002).
func TestMinecraft(t *testing.T) {
	addr := startMinecraft(t)
	// Minecraft gathers the RCON output of all connections in one place:
	// commands of two connections at the same moment mix their answers
	// (issue #104). The reference answers therefore come before the panel
	// talks to the server, which since a7d3dd9 sends list at once for the
	// first viewer.
	wantList := direct(t, addr, "list")
	wantHelp := direct(t, addr, "help")
	s := newStack(t, addr, "rconpw")

	t.Cleanup(func() {
		if t.Failed() {
			for line := range strings.Lines(s.logs.String()) {
				if strings.Contains(line, `"err"`) || strings.Contains(line, "rcon.") {
					t.Log(line)
				}
			}
		}
	})
	ws := s.console("admin")
	r, code := s.send("admin", "list")
	if want := wantList; code != http.StatusOK || r.Response != want {
		t.Errorf("list = %d %q, direct %q", code, r.Response, want)
	}
	var ev struct {
		Type string
		Data commandResult
	}
	if err := readJSON(ws, &ev); err != nil || ev.Type != "event" || ev.Data.RequestID != r.RequestID || ev.Data.Response != r.Response {
		t.Errorf("console event = %+v %v", ev, err)
	}
	r, code = s.send("admin", "help")
	if want := wantHelp; code != http.StatusOK || r.Response != want || len(want) <= 4096 {
		t.Errorf("help = %d, %d bytes; direct %d bytes; equal %v", code, len(r.Response), len(want), r.Response == want)
	}

	if _, code := s.send("admin", "scoreboard objectives add rcd dummy"); code != http.StatusOK {
		t.Fatalf("objective = %d", code)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	wrong := []string{}
	for _, user := range []string{"admin", "sa1", "sa2"} {
		for i := range 20 {
			wg.Go(func() {
				player := fmt.Sprintf("%s_%d", user, i)
				r, code := s.send(user, fmt.Sprintf("scoreboard players set %s rcd %d", player, i+1))
				if code != http.StatusOK || !strings.Contains(r.Response, player+" ") {
					mu.Lock()
					wrong = append(wrong, fmt.Sprintf("%s: %d %q", player, code, r.Response))
					mu.Unlock()
				}
			})
		}
	}
	wg.Wait()
	if len(wrong) > 0 {
		t.Errorf("answers at the wrong sender or missing: %v", wrong)
	}
	if n := logtest.WaitCount(t, s.logs, `"event":"rcon.connected"`, 1); n != 1 {
		t.Errorf("rcon.connected %d times, want 1", n)
	}
}

// TestMinecraftTellraw sends a say with sender through the panel, which
// renders it as tellraw (D-083), and checks that the server of
// MINECRAFT_VERSION takes the format (#235). From 1.13 on the server parses
// the text before it looks for players, so with nobody online the answer
// names the missing player, not a syntax error. 1.7.10 looks for the
// player first, so a player joins and has to receive the message.
func TestMinecraftTellraw(t *testing.T) {
	rconAddr, gameAddr := startMinecraftGame(t)
	s := newStack(t, rconAddr, "rconpw")
	const text = `hello "from" \ rcd §`
	if os.Getenv("MINECRAFT_VERSION") != "1.7.10" {
		r, code := s.send("admin", "say "+text)
		if code != http.StatusOK || r.Response != "No player was found" {
			t.Fatalf("say = %d %q, want the answer for no player", code, r.Response)
		}
		return
	}
	chat := joinLegacy(t, gameAddr, "rcdbot")
	r, code := s.send("admin", "say "+text)
	if code != http.StatusOK || strings.Contains(r.Response, "Invalid json") {
		t.Fatalf("say = %d %q", code, r.Response)
	}
	deadline := time.After(30 * time.Second)
	for {
		select {
		case msg, ok := <-chat:
			if !ok {
				t.Fatal("the player lost the connection before the message")
			}
			parts, err := chatParts(msg)
			if err == nil && slices.Equal(parts, []string{"admin: ", text}) {
				return
			}
			t.Logf("chat: %s (%v)", msg, err)
		case <-deadline:
			t.Fatal("the player did not receive the message")
		}
	}
}

// chatParts returns the texts of the extra parts of a chat component. The
// server writes them again in its own form: 1.7.10 compacts a part with
// text only to a plain string, so both forms count.
func chatParts(msg string) ([]string, error) {
	var c struct{ Extra []json.RawMessage }
	if err := json.Unmarshal([]byte(msg), &c); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(c.Extra))
	for _, raw := range c.Extra {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			out = append(out, s)
			continue
		}
		var p struct{ Text string }
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
		out = append(out, p.Text)
	}
	return out, nil
}

// joinLegacy joins a server of protocol 5 (Minecraft 1.7.6 to 1.7.10) in
// offline mode as name and returns the chat messages it receives, as JSON.
// It answers keep-alives until the test ends.
func joinLegacy(t *testing.T, addr, name string) <-chan string {
	t.Helper()
	var d net.Dialer
	conn, err := d.DialContext(context.Background(), "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	host, port, _ := net.SplitHostPort(addr)
	p, _ := strconv.Atoi(port)
	hs := append(varint(nil, 5), mcString(host)...)
	hs = binary.BigEndian.AppendUint16(hs, uint16(p)) //nolint:gosec // a port
	hs = varint(hs, 2)
	if err := writePacket(conn, 0x00, hs); err != nil {
		t.Fatal(err)
	}
	if err := writePacket(conn, 0x00, mcString(name)); err != nil {
		t.Fatal(err)
	}
	r := bufio.NewReader(conn)
	_ = conn.SetReadDeadline(time.Now().Add(time.Minute))
	// Login: success (0x02), then play: wait for join game (0x01).
	for _, want := range []int32{0x02, 0x01} {
		for {
			id, _, err := readPacket(r)
			if err != nil {
				t.Fatalf("join: %v", err)
			}
			if id == want {
				break
			}
			if want == 0x02 && id == 0x00 {
				t.Fatal("join: the server refused the login")
			}
		}
	}
	_ = conn.SetReadDeadline(time.Time{})
	chat := make(chan string, 16)
	go func() {
		defer close(chat)
		for {
			id, body, err := readPacket(r)
			if err != nil {
				return
			}
			switch id {
			case 0x00: // keep-alive: the same ID back
				if writePacket(conn, 0x00, body) != nil {
					return
				}
			case 0x02: // chat message: one string
				if n, k := binary.Uvarint(body); k > 0 && uint64(len(body)-k) >= n {
					select {
					case chat <- string(body[k : k+int(n)]): //nolint:gosec // bounded by the body
					default:
					}
				}
			}
		}
	}()
	return chat
}

func varint(b []byte, v int32) []byte { return binary.AppendUvarint(b, uint64(uint32(v))) } //nolint:gosec // the protocol's unsigned form

func mcString(s string) []byte { return append(varint(nil, int32(len(s))), s...) } //nolint:gosec // short test strings

func writePacket(w io.Writer, id int32, body []byte) error {
	p := append(varint(nil, id), body...)
	_, err := w.Write(append(varint(nil, int32(len(p))), p...)) //nolint:gosec // short packets
	return err
}

// readPacket reads one uncompressed packet of at most 2 MiB.
func readPacket(r *bufio.Reader) (int32, []byte, error) {
	n, err := binary.ReadUvarint(r)
	if err != nil {
		return 0, nil, err
	}
	if n == 0 || n > 2<<20 {
		return 0, nil, fmt.Errorf("packet length %d", n)
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return 0, nil, err
	}
	id, k := binary.Uvarint(b)
	if k <= 0 {
		return 0, nil, errors.New("packet ID")
	}
	return int32(id), b[k:], nil //nolint:gosec // packet IDs are small
}

// TestChatParts: the decoder of the chat check takes both forms of a part,
// the plain string of 1.7.10 (nightly run of #235) and the object.
func TestChatParts(t *testing.T) {
	for _, msg := range []string{
		`{"extra":["admin: ","hello \"from\" \\ rcd §"],"text":""}`,
		`{"extra":[{"text":"admin: "},{"text":"hello \"from\" \\ rcd §"}],"text":""}`,
	} {
		got, err := chatParts(msg)
		if err != nil || !slices.Equal(got, []string{"admin: ", `hello "from" \ rcd §`}) {
			t.Errorf("chatParts(%s) = %q, %v", msg, got, err)
		}
	}
	if _, err := chatParts(`{"extra":[1]}`); err == nil {
		t.Error("a part that is neither string nor object passed")
	}
}
