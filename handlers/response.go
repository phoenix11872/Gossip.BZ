package handlers

import (
	"encoding/json"
	"log"
	"net/http"
)

func writeJson(w http.ResponseWriter, status int , v any){
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err:= json.NewEncoder(w).Encode(v); err!= nil{
		log.Printf("Error encoding JSON: %v", err)
		// http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
}
func writeError(w http.ResponseWriter, status int, message string){
	writeJson(w, status, map[string]string{"error": message})
}