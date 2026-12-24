package httpapi
import ("database/sql"; "errors"; "net/http")
type noteView struct { View string `json:"view"` }
func (s *Server) getNoteView(w http.ResponseWriter, r *http.Request) {
 var v string
 err:=s.db.QueryRowContext(r.Context(), `SELECT COALESCE(v.view,'cards') FROM notes n LEFT JOIN note_views v ON v.note_id=n.id WHERE n.id=? AND n.is_deleted=0`,r.PathValue("id")).Scan(&v)
 if errors.Is(err,sql.ErrNoRows) { writeError(w,404,"note_not_found","Note not found"); return }
 if err!=nil { writeError(w,500,"database_error","Could not load note view"); return }
 writeJSON(w,200,noteView{v})
}
func (s *Server) setNoteView(w http.ResponseWriter, r *http.Request) {
 var v noteView
 if !decodeJSON(w,r,&v) { return }
 if v.View!="cards" && v.View!="list" && v.View!="grid" && v.View!="compact" { writeError(w,400,"invalid_view","Invalid note view"); return }
 res,err:=s.db.ExecContext(r.Context(),`INSERT INTO note_views(note_id,view) SELECT id,? FROM notes WHERE id=? AND is_deleted=0 ON CONFLICT(note_id) DO UPDATE SET view=excluded.view`,v.View,r.PathValue("id"))
 if err!=nil { writeError(w,500,"database_error","Could not save note view"); return }
 n,err:=res.RowsAffected()
 if err!=nil { writeError(w,500,"database_error","Could not save note view"); return }
 if n==0 { writeError(w,404,"note_not_found","Note not found"); return }
 writeJSON(w,200,v)
}
