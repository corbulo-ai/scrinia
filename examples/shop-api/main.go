// Command shop-api is the example Scrinia's documentation asks about.
package main

import (
	"database/sql"
	"log"
	"net/http"
	"os"

	"example.com/shop-api/store"
)

type server struct {
	orders *store.Orders
	files  string
}

func main() {
	db, err := sql.Open("postgres", os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	s := &server{orders: store.New(db), files: os.Getenv("FILES_DIR")}
	http.HandleFunc("GET /orders/{id}", s.getOrder)
	http.HandleFunc("POST /orders/{id}/cancel", s.cancelOrder)
	http.HandleFunc("DELETE /files/{name}", requireAdmin(s.deleteFile))
	http.HandleFunc("POST /cleanup/{name}", s.cleanup)
	log.Fatal(http.ListenAndServe(":8080", nil))
}

func (s *server) getOrder(w http.ResponseWriter, r *http.Request) {
	status, err := s.orders.Status(r.Context(), r.PathValue("id"))
	if err != nil {
		http.Error(w, "no such order", http.StatusNotFound)
		return
	}
	w.Write([]byte(status))
}

func (s *server) cancelOrder(w http.ResponseWriter, r *http.Request) {
	if err := s.orders.Cancel(r.Context(), r.PathValue("id")); err != nil {
		http.Error(w, "not cancelled", http.StatusConflict)
	}
}

func (s *server) deleteFile(w http.ResponseWriter, r *http.Request) {
	if err := store.Remove(s.files, r.PathValue("name")); err != nil {
		http.Error(w, "failed", http.StatusInternalServerError)
	}
}

func (s *server) cleanup(w http.ResponseWriter, r *http.Request) {
	if err := store.Remove(s.files, r.PathValue("name")); err != nil {
		http.Error(w, "failed", http.StatusInternalServerError)
	}
}

func requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Token") != os.Getenv("ADMIN_TOKEN") {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next(w, r)
	}
}
