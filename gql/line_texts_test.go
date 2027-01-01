package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

const lineTextsGo = `package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
)

type rec struct {
	Name string
	Subs map[string]int
}

type server struct {
	peer net.Conn
	recs map[string]*rec
}

func (s *server) line(name string) {
	b := []byte("SUB ")
	b = append(b, name...)
	b = append(b, "\r\n"...)
	s.peer.Write(b)
}

func (s *server) FromJSON(w http.ResponseWriter, r *http.Request) {
	data, _ := io.ReadAll(r.Body)
	var x rec
	if err := json.Unmarshal(data, &x); err != nil {
		return
	}
	s.line(x.Name)
	for k := range x.Subs {
		s.line(k)
	}
}

func (s *server) FromQuery(w http.ResponseWriter, r *http.Request) { s.line(r.URL.Query().Get("n")) }

func (s *server) FromHeader(w http.ResponseWriter, r *http.Request) { s.line(r.Header.Get("n")) }

func (s *server) FromTar(w http.ResponseWriter, r *http.Request) {
	tr := tar.NewReader(r.Body)
	h, _ := tr.Next()
	s.line(h.Name)
}

func (s *server) FromUnescape(w http.ResponseWriter, r *http.Request) {
	v, _ := url.QueryUnescape(r.Header.Get("n"))
	s.line(v)
}

func (s *server) FromLine(c net.Conn) {
	rd := bufio.NewReader(c)
	l, _ := rd.ReadString('\n')
	s.line(strings.TrimSpace(l))
}

func (s *server) FromScanner(c net.Conn) {
	sc := bufio.NewScanner(c)
	for sc.Scan() {
		s.line(sc.Text())
	}
}

func (s *server) FromRaw(c net.Conn) {
	buf := make([]byte, 512)
	n, _ := c.Read(buf)
	s.line(string(buf[:n]))
}

func (s *server) FromParser(c net.Conn) {
	buf := make([]byte, 512)
	n, _ := c.Read(buf)
	start := 0
	for i := 0; i < n; i++ {
		switch buf[i] {
		case '\n':
			s.line(string(buf[start:i]))
			start = i + 1
		}
	}
}

func (s *server) Encoded(w http.ResponseWriter, r *http.Request) {
	data, _ := io.ReadAll(r.Body)
	s.line(base64.StdEncoding.EncodeToString(data))
}

func (s *server) Logged(w http.ResponseWriter, r *http.Request) { log.Printf("got %s %d", r.FormValue("n"), 5) }

func valid(s string) bool { return !strings.ContainsAny(s, " \r\n") }

func (s *server) Checked(w http.ResponseWriter, r *http.Request) {
	v := r.FormValue("n")
	if !valid(v) {
		return
	}
	s.line(v)
}

func (s *server) Stored(w http.ResponseWriter, r *http.Request) {
	b, _ := os.ReadFile("state")
	s.line(string(b))
	s.recs["a"] = &rec{Name: r.FormValue("n")}
}

func (s *server) FromStore(w http.ResponseWriter, r *http.Request) { s.line(s.recs["a"].Name) }

func (s *server) Format(w http.ResponseWriter, r *http.Request) {
	fmt.Fprintf(s.peer, "MSG %s\r\n", r.FormValue("n"))
	s.peer.Write([]byte("X " + r.FormValue("m") + "\r\n"))
	var bb bytes.Buffer
	bb.WriteString("GET ")
	bb.WriteString(r.FormValue("k"))
	bb.WriteString("\r\n")
	s.peer.Write(bb.Bytes())
	s.peer.Write([]byte(fmt.Sprintf("SET %s %d\r\n", r.FormValue("j"), 5)))
	s.peer.Write([]byte(strings.Join([]string{"A", r.FormValue("i")}, " ") + "\n"))
}

func main() {
	c, _ := net.Dial("tcp", "peer:1")
	s := &server{peer: c, recs: map[string]*rec{}}
	for p, h := range map[string]http.HandlerFunc{"/a": s.FromJSON, "/b": s.FromQuery, "/c": s.FromHeader, "/d": s.FromTar, "/e": s.FromUnescape, "/f": s.Encoded, "/g": s.Checked, "/h": s.Stored, "/i": s.FromStore, "/j": s.Format, "/k": s.Logged} {
		http.HandleFunc(p, h)
	}
	l, _ := net.Listen("tcp", ":2")
	go http.ListenAndServe(":1", nil)
	for {
		c, _ := l.Accept()
		s.FromLine(c)
		s.FromScanner(c)
		s.FromRaw(c)
		s.FromParser(c)
	}
}
`

const lineTextsC = `#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

struct buf { char *data; size_t len; };

void addText(struct buf *b, const char *s, size_t n) {
  memcpy(b->data + b->len, s, n);
  b->len += n;
}

void reply(struct buf *b, const char *name) {
  addText(b, "KEY ", 4);
  addText(b, name, strlen(name));
  addText(b, "\r\n", 2);
}

int main(int argc, char **argv) {
  struct buf b = {malloc(1000), 0};
  reply(&b, getenv("NAME"));
  char line[100];
  snprintf(line, sizeof line, "GET %s\n", argv[1]);
  write(1, line, strlen(line));
  return write(1, b.data, b.len) < 0;
}
`

const lineTextsNumbers = `package m;

public class W {
  private static final byte LF = 10;
  private static final int CRLF = (13 << 8) | 10;

  static void writeShort(java.io.ByteArrayOutputStream b, int v) { b.write(v >> 8); b.write(v); }

  static void writeText(java.io.ByteArrayOutputStream b, String s) { b.writeBytes(s.getBytes()); }

  public static void header(java.io.ByteArrayOutputStream b, String name) {
    writeText(b, name);
    writeShort(b, CRLF);
  }

  public static void status(java.io.ByteArrayOutputStream b, String status) {
    b.writeBytes(status.getBytes());
    b.write(LF);
  }
}
`

const lineTextsPython = `import base64
import json
import re
import socket

from flask import Flask, request

app = Flask(__name__)
peer = socket.create_connection(("peer", 1))


def send(name):
    line = "SUB " + name + "\r\n"
    peer.sendall(line.encode())


@app.route("/a", methods=["POST"])
def unchecked():
    send(json.loads(request.data)["name"])
    return ""


def valid(name):
    return "\n" not in name and "\r" not in name


@app.route("/b")
def checked():
    name = request.args.get("n")
    if not valid(name):
        return "bad"
    peer.sendall(f"PUB {name}\r\n".encode())
    return ""


@app.route("/c")
def encoded():
    name = base64.b64encode(request.data).decode()
    peer.sendall(("SET " + name + "\r\n").encode())
    return ""


def lines(conn):
    for line in conn.makefile():
        for word in line.split():
            peer.sendall(("GET " + word + "\r\n").encode())


@app.route("/d")
def table():
    with open("table.csv", "a") as f:
        f.write("%s;%d\n" % (request.args["n"], 5))
    return ""
`

const lineTextsTypeScript = "import express from \"express\";\nimport * as fs from \"fs\";\nimport * as net from \"net\";\n\nconst peer = net.connect(1, \"peer\");\nconst app = express();\n\nfunction send(name: string) {\n  peer.write(\"SUB \" + name + \"\\r\\n\");\n}\n\napp.post(\"/a\", (req, res) => {\n  send(JSON.parse(req.body).name);\n  res.end();\n});\n\nfunction valid(name: string): boolean {\n  return !name.includes(\"\\n\") && !name.includes(\"\\r\");\n}\n\napp.get(\"/b\", (req, res) => {\n  const name = String(req.query.n);\n  if (!valid(name)) {\n    return;\n  }\n  peer.write(`PUB ${name}\\r\\n`);\n  res.end();\n});\n\napp.get(\"/c\", (req, res) => {\n  const name = encodeURIComponent(String(req.query.n));\n  peer.write(`SET ${name}\\r\\n`);\n  res.end();\n});\n\napp.get(\"/d\", (req, res) => {\n  fs.appendFileSync(\"table.csv\", req.query.n + \";5\\n\");\n  res.end();\n});\n"

const lineTextsJava = `package m;

import jakarta.servlet.http.HttpServlet;
import jakarta.servlet.http.HttpServletRequest;
import jakarta.servlet.http.HttpServletResponse;
import java.io.FileWriter;
import java.io.IOException;
import java.io.OutputStream;
import java.net.Socket;
import java.net.URLEncoder;
import java.nio.charset.StandardCharsets;

public class App extends HttpServlet {
  private OutputStream peer;

  void send(String name) throws IOException {
    String line = "SUB " + name + "\r\n";
    peer.write(line.getBytes(StandardCharsets.UTF_8));
  }

  static boolean valid(String name) {
    return name.indexOf('\n') < 0 && !name.contains("\r");
  }

  @Override
  protected void doGet(HttpServletRequest req, HttpServletResponse resp) throws IOException {
    peer = new Socket("peer", 1).getOutputStream();
    send(req.getParameter("n"));
  }

  @Override
  protected void doPut(HttpServletRequest req, HttpServletResponse resp) throws IOException {
    String name = req.getParameter("n");
    if (!valid(name)) {
      return;
    }
    StringBuilder b = new StringBuilder();
    b.append("PUB ").append(name).append("\r\n");
    peer.write(b.toString().getBytes(StandardCharsets.UTF_8));
  }

  @Override
  protected void doPost(HttpServletRequest req, HttpServletResponse resp) throws IOException {
    peer.write(("SET " + URLEncoder.encode(req.getParameter("n"), "UTF-8") + "\r\n").getBytes());
    try (FileWriter f = new FileWriter("table.csv", true)) {
      f.write(req.getParameter("m") + ";5\n");
      f.write(String.format("%s;%d\n", req.getParameter("k"), 5));
    }
  }
}
`

// lineText is a row of Query.lineTexts.
type lineText struct {
	Kind   *string
	Tested bool
	Cut    bool
	At     *struct{ Place string }
	Field  *struct{ Name string }
	Lines  []struct {
		Text    struct{ Place string }
		Through []struct{ Name string }
	}
}

// lineTextsOf are the rows by the line they come to, each as its kind and place or field, "tested" before one that is tested.
func lineTextsOf(t *testing.T, r *heldfixture.Held, args string) map[string][]string {
	t.Helper()
	var got struct{ LineTexts gqlRows[lineText] }
	askGQL(t.Context(), t, r.Reader, newSession(t), `{ lineTexts`+args+` { total complete rows(first: 100) { kind tested cut at { place } field { name } lines { text { place } through { name } } } } }`, &got)
	require.NotEmpty(t, got.LineTexts.Rows)
	require.False(t, got.LineTexts.Complete, "a key written into a map is not followed")
	out := map[string][]string{}
	for _, x := range got.LineTexts.Rows {
		what := "unknown "
		if x.Kind != nil {
			what = *x.Kind + " "
		}
		if x.Tested {
			what = "tested " + what
		} else if x.Cut {
			what = "cut " + what
		}
		if x.At != nil {
			what += x.At.Place
		} else {
			what += x.Field.Name
		}
		for _, l := range x.Lines {
			out[l.Text.Place] = append(out[l.Text.Place], what)
		}
	}
	return out
}

// TestLineTexts: what a peer or a file chooses is found at the line it is put into, through a decoder, a field and a map. What was cut or
// encoded (FromHeader, FromLine, FromScanner, Encoded) is not, and what was tested, or cut by code of its own (FromParser), says so.
func TestLineTexts(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, args string
		files      map[string]string
		hold       func(testing.TB, map[string]string) *heldfixture.Held
		want       map[string][]string
	}{
		{name: "go", files: map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "main.go": lineTextsGo}, want: map[string][]string{
			"main.go:121": {"Request main.go:120"},
			"main.go:122": {"Request main.go:120"},
			"main.go:125": {"Request main.go:120"},
			"main.go:128": {"Request main.go:120"},
			"main.go:129": {"Request main.go:120"},
			"main.go:31":  {"Request main.go:48", "Request main.go:52", "Request main.go:112", "Read main.go:113", "Read main.go:77", "Decoded example.com/m.rec.Name", "Decoded example.com/m.rec.Subs", "Decoded main.go:59", "tested Request main.go:104", "tested Read main.go:83"},
		}},
		{name: "logs", args: "(logs: true)", files: map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "main.go": lineTextsGo}, want: map[string][]string{
			"main.go:100": {"Request main.go:100"},
		}},
		{name: "in a file", args: `(in: "b.go")`, files: map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "main.go": lineTextsGo, "b.go": `package main

import "net/http"

func (s *server) FromB(w http.ResponseWriter, r *http.Request) { s.line(r.FormValue("b")) }

func init() { http.HandleFunc("/z", (&server{}).FromB) }
`}, want: map[string][]string{"main.go:31": {"Request b.go:5"}}},
		{name: "a local that a decoder fills", files: map[string]string{"go.mod": "module m\n\ngo 1.22\n", "f.go": `package main

import (
	"encoding/json"
	"net/http"
)

func serve(w http.ResponseWriter, r *http.Request) {
	var sent struct{ Kind string }
	var keys map[string]string
	if json.NewDecoder(r.Body).Decode(&sent) != nil || json.NewDecoder(r.Body).Decode(&keys) != nil {
		return
	}
	w.Write([]byte("kind: " + sent.Kind + "\n"))
	for k := range keys {
		w.Write([]byte("key: " + k + "\n"))
	}
}

func main() { http.HandleFunc("/", serve) }
`}, want: map[string][]string{"f.go:14": {"Decoded f.go:9"}, "f.go:16": {"Decoded f.go:10"}}},
		{name: "python", files: map[string]string{"requirements.txt": "flask==3.0.0\n", "app.py": lineTextsPython}, want: map[string][]string{
			"app.py:13": {"Request app.py:19"},
			"app.py:32": {"tested Request app.py:29"},
			"app.py:52": {"Request app.py:52"},
		}},
		{name: "typescript", files: map[string]string{"package.json": `{"name": "m", "dependencies": {"express": "4.18.2"}}`, "app.ts": lineTextsTypeScript}, want: map[string][]string{
			"app.ts:9":  {"Request app.ts:13"},
			"app.ts:26": {"tested Request app.ts:22"},
			"app.ts:37": {"Request app.ts:37"},
		}},
		{name: "c", files: map[string]string{"s.c": lineTextsC}, want: map[string][]string{
			"s.c:15": {"Started s.c:21"},
			"s.c:23": {"Caller s.c:19"},
		}},
		{name: "line ends as numbers", hold: heldfixture.HoldJava, files: map[string]string{"W.java": lineTextsNumbers}, want: map[string][]string{
			"W.java:12": {"Caller W.java:11"},
			"W.java:17": {"Caller W.java:16"},
		}},
		{name: "java", hold: heldfixture.HoldJava, files: map[string]string{"App.java": lineTextsJava}, want: map[string][]string{
			"App.java:17": {"Caller App.java:16"},
			"App.java:38": {"tested unknown App.java:33"},
			"App.java:46": {"unknown App.java:46"},
			"App.java:47": {"unknown App.java:47"},
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			hold := heldfixture.Hold
			if tt.hold != nil {
				hold = tt.hold
			}
			got := lineTextsOf(t, hold(t, tt.files), tt.args)
			require.Len(t, got, len(tt.want))
			for line, from := range tt.want {
				require.ElementsMatch(t, from, got[line], line)
			}
		})
	}
}
