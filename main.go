package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
)

type Server struct {
	DB *pgxpool.Pool
}

type User struct {
	ID          int64     `json:"id"`
	Email       string    `json:"email"`
	DisplayName string    `json:"display_name"`
	CreatedAt   time.Time `json:"created_at"`
}

type PantryItem struct {
	ID       int64    `json:"id"`
	UserID   int64    `json:"user_id"`
	Name     string   `json:"name"`
	Quantity float64  `json:"quantity"`
	Unit     *string  `json:"unit,omitempty"`
	Tags     []string `json:"tags"`
}

type Profile struct {
	ID             int64     `json:"id"`
	UserID         int64     `json:"user_id"`
	Name           string    `json:"name"`
	Kind           string    `json:"kind"`
	Diet           *string   `json:"diet,omitempty"`
	Allergies      []string  `json:"allergies"`
	Dislikes       []string  `json:"dislikes"`
	Cuisines       []string  `json:"cuisines"`
	MaxTimeMinutes *int      `json:"max_time_minutes,omitempty"`
	Difficulty     *string   `json:"difficulty,omitempty"`
	MaxIngredients *int      `json:"max_ingredients,omitempty"`
	IsActive       bool      `json:"is_active"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type RecipeRequest struct {
	UserID   int64    `json:"user_id"`
	Servings int      `json:"servings"`
	MustUse  []string `json:"must_use"`
	Avoid    []string `json:"avoid"`
}

type Recipe struct {
	Title       string   `json:"title"`
	Servings    int      `json:"servings"`
	Ingredients []string `json:"ingredients"`
	Steps       []string `json:"steps"`
	Notes       []string `json:"notes"`
}

func main() {
	_ = godotenv.Load()
	ctx := context.Background()

	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL not set")
	}

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		log.Fatalf("db pool: %v", err)
	}
	defer pool.Close()

	// Run schema on startup (idempotent)
	if err := runSchema(ctx, pool); err != nil {
		log.Fatalf("apply schema: %v", err)
	}

	s := &Server{DB: pool}

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)

	r.Route("/users", func(r chi.Router) {
		r.Post("/", s.createUser)
		r.Get("/{userID}", s.getUser)

		r.Route("/{userID}/pantry", func(r chi.Router) {
			r.Put("/", s.replacePantry)
			r.Post("/", s.addPantryItem)
			r.Get("/", s.listPantry)
			r.Delete("/{itemID}", s.deletePantryItem)
		})

		r.Route("/{userID}/profiles", func(r chi.Router) {
			r.Post("/", s.createProfile)
			r.Get("/", s.listProfiles)
			r.Patch("/{profileID}", s.updateProfile)
			r.Post("/{profileID}/activate", s.activateProfile)
			r.Get("/active", s.getActiveProfile)
		})
	})

	r.Post("/recipes/generate", s.generateRecipe)

	port := os.Getenv("PORT")
	if port == "" { port = "8000" }
	log.Printf("listening on :%s", port)
	if err := http.ListenAndServe(":"+port, r); err != nil {
		log.Fatal(err)
	}
}

func runSchema(ctx context.Context, pool *pgxpool.Pool) error {
	sql := mustRead("db/schema.sql")
	_, err := pool.Exec(ctx, string(sql))
	return err
}

func mustRead(path string) []byte {
	b, err := os.ReadFile(path)
	if err != nil { log.Fatalf("read %s: %v", path, err) }
	return b
}

// ─── Users ───────────────────────────────────────────────────────────────────
func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	var in struct{ Email, DisplayName string }
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil { http.Error(w, err.Error(), 400); return }
	if in.Email == "" || in.DisplayName == "" { http.Error(w, "email and display_name required", 400); return }

	row := s.DB.QueryRow(r.Context(), `INSERT INTO users(email, display_name) VALUES ($1,$2) RETURNING id, email, display_name, created_at`, in.Email, in.DisplayName)
	var u User
	if err := row.Scan(&u.ID, &u.Email, &u.DisplayName, &u.CreatedAt); err != nil { http.Error(w, err.Error(), 500); return }
	writeJSON(w, 201, u)
}

func (s *Server) getUser(w http.ResponseWriter, r *http.Request) {
	uid, err := intParam(chi.URLParam(r, "userID")); if err != nil { http.Error(w, err.Error(), 400); return }
	row := s.DB.QueryRow(r.Context(), `SELECT id,email,display_name,created_at FROM users WHERE id=$1`, uid)
	var u User
	if err := row.Scan(&u.ID,&u.Email,&u.DisplayName,&u.CreatedAt); err != nil { http.Error(w, "user not found", 404); return }
	writeJSON(w, 200, u)
}

// ─── Pantry ──────────────────────────────────────────────────────────────────
func (s *Server) replacePantry(w http.ResponseWriter, r *http.Request) {
	uid, err := intParam(chi.URLParam(r, "userID")); if err != nil { http.Error(w, err.Error(), 400); return }
	var items []PantryItem
	if err := json.NewDecoder(r.Body).Decode(&items); err != nil { http.Error(w, err.Error(), 400); return }

	tx, err := s.DB.Begin(r.Context())
	if err != nil { http.Error(w, err.Error(), 500); return }
	defer tx.Rollback(r.Context())
	_, err = tx.Exec(r.Context(), `DELETE FROM pantry_items WHERE user_id=$1`, uid)
	if err != nil { http.Error(w, err.Error(), 500); return }
	for _, it := range items {
		_, err := tx.Exec(r.Context(), `INSERT INTO pantry_items(user_id,name,quantity,unit,tags) VALUES ($1,$2,$3,$4,$5)`, uid, it.Name, it.Quantity, it.Unit, stringArray(it.Tags))
		if err != nil { http.Error(w, err.Error(), 500); return }
	}
	if err := tx.Commit(r.Context()); err != nil { http.Error(w, err.Error(), 500); return }
	writeJSON(w, 200, map[string]any{"status":"ok"})
}

func (s *Server) addPantryItem(w http.ResponseWriter, r *http.Request) {
	uid, err := intParam(chi.URLParam(r, "userID")); if err != nil { http.Error(w, err.Error(), 400); return }
	var it PantryItem
	if err := json.NewDecoder(r.Body).Decode(&it); err != nil { http.Error(w, err.Error(), 400); return }
	row := s.DB.QueryRow(r.Context(), `INSERT INTO pantry_items(user_id,name,quantity,unit,tags) VALUES ($1,$2,$3,$4,$5) RETURNING id`, uid, it.Name, it.Quantity, it.Unit, stringArray(it.Tags))
	if err := row.Scan(&it.ID); err != nil { http.Error(w, err.Error(), 500); return }
	it.UserID = uid
	writeJSON(w, 201, it)
}

func (s *Server) listPantry(w http.ResponseWriter, r *http.Request) {
	uid, err := intParam(chi.URLParam(r, "userID")); if err != nil { http.Error(w, err.Error(), 400); return }
	rows, err := s.DB.Query(r.Context(), `SELECT id,user_id,name,quantity,unit,tags FROM pantry_items WHERE user_id=$1 ORDER BY id`, uid)
	if err != nil { http.Error(w, err.Error(), 500); return }
	defer rows.Close()
	var out []PantryItem
	for rows.Next() {
		var it PantryItem
		var tags []string
		if err := rows.Scan(&it.ID,&it.UserID,&it.Name,&it.Quantity,&it.Unit,&tags); err != nil { http.Error(w, err.Error(), 500); return }
		it.Tags = tags
		out = append(out, it)
	}
	writeJSON(w, 200, out)
}

func (s *Server) deletePantryItem(w http.ResponseWriter, r *http.Request) {
	uid, err := intParam(chi.URLParam(r, "userID")); if err != nil { http.Error(w, err.Error(), 400); return }
	itemID, err := intParam(chi.URLParam(r, "itemID")); if err != nil { http.Error(w, err.Error(), 400); return }
	cmd, err := s.DB.Exec(r.Context(), `DELETE FROM pantry_items WHERE user_id=$1 AND id=$2`, uid, itemID)
	if err != nil { http.Error(w, err.Error(), 500); return }
	if cmd.RowsAffected() == 0 { http.Error(w, "not found", 404); return }
	writeJSON(w, 204, nil)
}

// ─── Profiles ────────────────────────────────────────────────────────────────
func (s *Server) createProfile(w http.ResponseWriter, r *http.Request) {
	uid, err := intParam(chi.URLParam(r, "userID")); if err != nil { http.Error(w, err.Error(), 400); return }
	var p Profile
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil { http.Error(w, err.Error(), 400); return }
	row := s.DB.QueryRow(r.Context(), `INSERT INTO profiles(user_id,name,kind,diet,allergies,dislikes,cuisines,max_time_minutes,difficulty,max_ingredients) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id,created_at,updated_at,is_active`, uid, p.Name, p.Kind, p.Diet, stringArray(p.Allergies), stringArray(p.Dislikes), stringArray(p.Cuisines), p.MaxTimeMinutes, p.Difficulty, p.MaxIngredients)
	if err := row.Scan(&p.ID, &p.CreatedAt, &p.UpdatedAt, &p.IsActive); err != nil { http.Error(w, err.Error(), 500); return }
	p.UserID = uid
	writeJSON(w, 201, p)
}

func (s *Server) listProfiles(w http.ResponseWriter, r *http.Request) {
	uid, err := intParam(chi.URLParam(r, "userID")); if err != nil { http.Error(w, err.Error(), 400); return }
	rows, err := s.DB.Query(r.Context(), `SELECT id,user_id,name,kind,diet,allergies,dislikes,cuisines,max_time_minutes,difficulty,max_ingredients,is_active,created_at,updated_at FROM profiles WHERE user_id=$1 ORDER BY id`, uid)
	if err != nil { http.Error(w, err.Error(), 500); return }
	defer rows.Close()
	var out []Profile
	for rows.Next() {
		var p Profile
		var diet *string
		var allergies, dislikes, cuisines []string
		if err := rows.Scan(&p.ID,&p.UserID,&p.Name,&p.Kind,&diet,&allergies,&dislikes,&cuisines,&p.MaxTimeMinutes,&p.Difficulty,&p.MaxIngredients,&p.IsActive,&p.CreatedAt,&p.UpdatedAt); err != nil { http.Error(w, err.Error(), 500); return }
		p.Diet = diet; p.Allergies = allergies; p.Dislikes = dislikes; p.Cuisines = cuisines
		out = append(out, p)
	}
	writeJSON(w, 200, out)
}

func (s *Server) updateProfile(w http.ResponseWriter, r *http.Request) {
	uid, err := intParam(chi.URLParam(r, "userID")); if err != nil { http.Error(w, err.Error(), 400); return }
	pid, err := intParam(chi.URLParam(r, "profileID")); if err != nil { http.Error(w, err.Error(), 400); return }
	var patch map[string]any
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil { http.Error(w, err.Error(), 400); return }
	if len(patch) == 0 { http.Error(w, "empty patch", 400); return }

	sets := []string{}
	args := []any{}
	idx := 1
	allowed := map[string]bool{"name":true,"kind":true,"diet":true,"allergies":true,"dislikes":true,"cuisines":true,"max_time_minutes":true,"difficulty":true,"max_ingredients":true}
	for k, v := range patch {
		if !allowed[k] { continue }
		sets = append(sets, fmt.Sprintf("%s=$%d", k, idx))
		if arr, ok := v.([]any); ok && (k=="allergies" || k=="dislikes" || k=="cuisines") {
			args = append(args, toStringSlice(arr))
		} else {
			args = append(args, v)
		}
		idx++
	}
	if len(sets)==0 { http.Error(w, "no valid fields", 400); return }
	args = append(args, uid, pid)
	sql := fmt.Sprintf("UPDATE profiles SET %s, updated_at=now() WHERE user_id=$%d AND id=$%d RETURNING id,user_id,name,kind,diet,allergies,dislikes,cuisines,max_time_minutes,difficulty,max_ingredients,is_active,created_at,updated_at", strings.Join(sets, ","), idx, idx+1)
	row := s.DB.QueryRow(r.Context(), sql, args...)
	var p Profile
	var diet *string
	var allergies, dislikes, cuisines []string
	if err := row.Scan(&p.ID,&p.UserID,&p.Name,&p.Kind,&diet,&allergies,&dislikes,&cuisines,&p.MaxTimeMinutes,&p.Difficulty,&p.MaxIngredients,&p.IsActive,&p.CreatedAt,&p.UpdatedAt); err != nil { http.Error(w, err.Error(), 500); return }
	p.Diet = diet; p.Allergies = allergies; p.Dislikes = dislikes; p.Cuisines = cuisines
	writeJSON(w, 200, p)
}

func (s *Server) activateProfile(w http.ResponseWriter, r *http.Request) {
	uid, err := intParam(chi.URLParam(r, "userID")); if err != nil { http.Error(w, err.Error(), 400); return }
	pid, err := intParam(chi.URLParam(r, "profileID")); if err != nil { http.Error(w, err.Error(), 400); return }
	tx, err := s.DB.Begin(r.Context()); if err != nil { http.Error(w, err.Error(), 500); return }
	defer tx.Rollback(r.Context())
	if _, err := tx.Exec(r.Context(), `UPDATE profiles SET is_active=false WHERE user_id=$1 AND is_active=true`, uid); err != nil { http.Error(w, err.Error(), 500); return }
	cmd, err := tx.Exec(r.Context(), `UPDATE profiles SET is_active=true WHERE user_id=$1 AND id=$2`, uid, pid)
	if err != nil { http.Error(w, err.Error(), 500); return }
	if cmd.RowsAffected()==0 { http.Error(w, "profile not found", 404); return }
	if err := tx.Commit(r.Context()); err != nil { http.Error(w, err.Error(), 500); return }
	writeJSON(w, 200, map[string]any{"status":"activated","profile_id":pid})
}

func (s *Server) getActiveProfile(w http.ResponseWriter, r *http.Request) {
	uid, err := intParam(chi.URLParam(r, "userID")); if err != nil { http.Error(w, err.Error(), 400); return }
	row := s.DB.QueryRow(r.Context(), `SELECT id,user_id,name,kind,diet,allergies,dislikes,cuisines,max_time_minutes,difficulty,max_ingredients,is_active,created_at,updated_at FROM profiles WHERE user_id=$1 AND is_active=true`, uid)
	var p Profile
	var diet *string
	var allergies, dislikes, cuisines []string
	if err := row.Scan(&p.ID,&p.UserID,&p.Name,&p.Kind,&diet,&allergies,&dislikes,&cuisines,&p.MaxTimeMinutes,&p.Difficulty,&p.MaxIngredients,&p.IsActive,&p.CreatedAt,&p.UpdatedAt); err != nil { http.Error(w, "no active profile", 404); return }
	p.Diet = diet; p.Allergies = allergies; p.Dislikes = dislikes; p.Cuisines = cuisines
	writeJSON(w, 200, p)
}

// ─── Recipe Generation (rule-based starter) ──────────────────────────────────
func (s *Server) generateRecipe(w http.ResponseWriter, r *http.Request) {
	var req RecipeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil { http.Error(w, err.Error(), 400); return }
	if req.UserID == 0 || req.Servings == 0 { http.Error(w, "user_id and servings required", 400); return }

	// Fetch pantry
	rows, err := s.DB.Query(r.Context(), `SELECT name, quantity, COALESCE(unit,'') FROM pantry_items WHERE user_id=$1`, req.UserID)
	if err != nil { http.Error(w, err.Error(), 500); return }
	defer rows.Close()
	pantry := map[string]struct{
		qty float64 
		unit string
		}{}
	for rows.Next() {
		var name, unit string; var qty float64
		if err := rows.Scan(&name,&qty,&unit); err != nil { http.Error(w, err.Error(), 500); return }
		pantry[strings.ToLower(name)] = struct{qty float64; unit string}{qty, unit}
	}

	// Active profile (optional)
	var prof *Profile
	pRow := s.DB.QueryRow(r.Context(), `SELECT id,user_id,name,kind,diet,allergies,dislikes,cuisines,max_time_minutes,difficulty,max_ingredients,is_active,created_at,updated_at FROM profiles WHERE user_id=$1 AND is_active=true`, req.UserID)
	var p Profile
	var diet *string
	var allergies, dislikes, cuisines []string
	if err := pRow.Scan(&p.ID,&p.UserID,&p.Name,&p.Kind,&diet,&allergies,&dislikes,&cuisines,&p.MaxTimeMinutes,&p.Difficulty,&p.MaxIngredients,&p.IsActive,&p.CreatedAt,&p.UpdatedAt); err == nil {
		p.Diet = diet; p.Allergies = allergies; p.Dislikes = dislikes; p.Cuisines = cuisines
		prof = &p
	}

	avoid := toSet(stringsToLower(req.Avoid))
	for _, a := range allergies { avoid[a] = true }
	for _, d := range dislikes { avoid[d] = true }

	must := stringsToLower(req.MustUse)

	// Very simple heuristic: pasta pomodoro when tomato + pasta available and vegetarian
	title := "Chef's Choice Pantry Pasta"
	ing := []string{}
	steps := []string{}
	notes := []string{}

	if _, ok := pantry["pasta"]; ok {
		ing = append(ing, fmt.Sprintf("%dg pasta", estimatePerServ(req.Servings, 80)))
		if t, ok := pantry["tomato"]; ok && !avoid["tomato"] {
			title = "Weeknight Tomato-Basil Pasta"
			ing = append(ing, fmt.Sprintf("%d %s tomatoes", int(t.qty), t.unit))
			if _, ok := pantry["basil"]; ok { ing = append(ing, "Handful basil leaves") }
			if _, ok := pantry["olive oil"]; ok { ing = append(ing, "Olive oil") }
			if _, ok := pantry["garlic"]; ok { ing = append(ing, "2 cloves garlic") }
			steps = []string{
				"Boil pasta in salted water until al dente.",
				"Sauté garlic in oil, add chopped tomatoes, simmer 8–10 min.",
				"Toss pasta with sauce, finish with torn basil.",
			}
			notes = append(notes, "Vegetarian friendly.")
		}
	}

	// Ensure must_use is present
	for _, m := range must {
		if _, ok := pantry[m]; ok && !containsIngredient(ing, m) { ing = append(ing, strings.Title(m)) }
	}

	// Respect cuisines/diet lightly
	if prof != nil {
		if prof.Diet != nil && *prof.Diet == "vegetarian" { notes = append(notes, "Generated to avoid meat.") }
		if len(prof.Cuisines) > 0 { notes = append(notes, fmt.Sprintf("Leaning toward %s cuisine.", strings.Join(prof.Cuisines, ", "))) }
		if prof.MaxIngredients != nil && len(ing) > *prof.MaxIngredients { notes = append(notes, "Trim ingredients to match profile.") }
	}

	if len(ing)==0 {
		// Fallback pantry stew
		title = "Pantry Mash-Up"
		ing = []string{"Whatever you have"}
		steps = []string{"Combine pantry items into a quick sauté or salad."}
	}

	rec := Recipe{Title: title, Servings: req.Servings, Ingredients: ing, Steps: steps, Notes: notes}
	writeJSON(w, 200, rec)
}

// ─── Helpers ─────────────────────────────────────────────────────────────────
func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if v == nil { return }
	enc := json.NewEncoder(w); enc.SetEscapeHTML(false); enc.Encode(v)
}

func intParam(s string) (int64, error) {
	if s == "" { return 0, errors.New("missing id") }
	i, err := strconv.ParseInt(s, 10, 64)
	if err != nil { return 0, errors.New("invalid id") }
	return i, nil
}

func stringArray(in []string) []string { return in }

func toStringSlice(in []any) []string {
	out := make([]string, 0, len(in))
	for _, v := range in { out = append(out, fmt.Sprint(v)) }
	return out
}

func toSet(in []string) map[string]bool { m := map[string]bool{}; for _, s := range in { m[s]=true }; return m }

func stringsToLower(in []string) []string { out := make([]string,len(in)); for i,s := range in { out[i]=strings.ToLower(s) }; return out }

func containsIngredient(list []string, needle string) bool {
	needle = strings.ToLower(needle)
	for _, s := range list { if strings.Contains(strings.ToLower(s), needle) { return true } }
	return false
}

func estimatePerServ(servings, base int) int { // grams per serving
	return servings * base
}


