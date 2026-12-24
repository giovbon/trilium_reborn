package httpapi
import (
 "encoding/json"
 "net/http"
 "path/filepath"
 "testing"
 "example.com/notes-core/backend/internal/database"
)
func TestPersistentNoteViews(t *testing.T) {
 db,err:=database.Open(filepath.Join(t.TempDir(),"views.db"))
 if err!=nil { t.Fatal(err) }; defer db.Close()
 h:=New(db,nil)
 a:=createTestNote(t,h,"A",nil)
 b:=createTestNote(t,h,"B",nil)
 path:="/api/notes/"+a.ID+"/view"
 check:=func(p,want string) {
  t.Helper()
  res:=doJSONRequest(t,h,http.MethodGet,p,nil)
  var v noteView
  if res.Code!=200 || json.Unmarshal(res.Body.Bytes(),&v)!=nil || v.View!=want { t.Fatalf("GET %s: %d %s",p,res.Code,res.Body.String()) }
 }
 check(path,"cards")
 for _,v:=range []string{"list","grid","cards","list"} {
  res:=doJSONRequest(t,h,http.MethodPut,path,map[string]string{"view":v})
  if res.Code!=200 { t.Fatalf("PUT: %d %s",res.Code,res.Body.String()) }
  check(path,v)
 }
 check("/api/notes/"+b.ID+"/view","cards")
 res:=doJSONRequest(t,h,http.MethodPut,path,map[string]string{"view":"invalid"})
 if res.Code!=400 { t.Fatalf("invalid view: %d",res.Code) }
 check(path,"list")
 res=doJSONRequest(t,h,http.MethodGet,"/api/notes/missing/view",nil)
 if res.Code!=404 { t.Fatalf("missing: %d",res.Code) }
}
