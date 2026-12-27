package pay

import (
	"encoding/json"
	"net/http"
)

// store keeps what the handler decoded.
var store []string

// create decodes the request's body: what a client sent. The request's path is another member: no client's body.
func create(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	var in Item
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, "bad item", http.StatusBadRequest)
		return
	}
	name := in.Name
	store = append(store, name, path)
}

// Serve routes /items to create on the default mux.
func Serve() error {
	http.HandleFunc("/items", create)
	return http.ListenAndServe(":8080", nil)
}
