package main

import (
	"log"
	"net/http"
	"net/http/cgi"
	"os/exec"
	"time"
)

func main() {
	gitPath, err := exec.LookPath("git")
	if err != nil {
		log.Fatal(err)
	}
	backend := &cgi.Handler{
		Path: gitPath,
		Args: []string{"http-backend"},
		Env:  []string{"GIT_PROJECT_ROOT=/srv/git", "GIT_HTTP_EXPORT_ALL=1"},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/hang/", func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(10 * time.Minute)
	})
	mux.Handle("/", backend)
	log.Fatal(http.ListenAndServe(":8080", mux))
}
