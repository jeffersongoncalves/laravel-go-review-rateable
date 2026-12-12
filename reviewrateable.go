// Package reviewrateable adds reviews with ratings on several criteria to any model of a
// Laravel for Go app: a review per user with a text, a department, a recommendation and an
// approval flag, one rating per criterion, and averages per criterion, department or overall.
//
// A take on codebyray/laravel-review-rateable. Go has no model classes, so the reviewed model
// is a Subject: its table and its id. The table is the morph type stored in reviewable_type.
package reviewrateable

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/schema"
)

// Subject is the reviewed model: its table (products) and its id.
type Subject struct {
	Table string
	ID    string
}

// Of returns the subject table/id; id is formatted with fmt.Sprint, so int, UUID and ULID keys fit.
func Of(table string, id any) Subject { return Subject{Table: table, ID: fmt.Sprint(id)} }

// Review is one review of a model.
type Review struct {
	ID             int64     `json:"id"`
	ReviewableType string    `json:"reviewable_type"`
	ReviewableID   string    `json:"reviewable_id"`
	UserID         *string   `json:"user_id"`
	Review         *string   `json:"review"`
	Department     string    `json:"department"`
	Recommend      bool      `json:"recommend"`
	Approved       bool      `json:"approved"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
	Ratings        []Rating  `json:"ratings,omitzero" model:"has_many"`
}

func (Review) TableName() string { return "reviews" }

// Rating returns the value given to key, false when the review didn't rate it.
func (r Review) Rating(key string) (int, bool) {
	i := slices.IndexFunc(r.Ratings, func(x Rating) bool { return x.Key == key })
	if i < 0 {
		return 0, false
	}
	return r.Ratings[i].Value, true
}

// Average is the mean of the review's ratings, 0 without ratings.
func (r Review) Average() float64 {
	if len(r.Ratings) == 0 {
		return 0
	}
	sum := 0
	for _, x := range r.Ratings {
		sum += x.Value
	}
	return float64(sum) / float64(len(r.Ratings))
}

// Rating is the value a review gives one criterion.
type Rating struct {
	ID        int64     `json:"id"`
	ReviewID  int64     `json:"review_id"`
	Key       string    `json:"key"`
	Value     int       `json:"value"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (Rating) TableName() string { return "ratings" }

// Migrations creates the reviews and ratings tables.
var Migrations = []db.Migration{{Name: "2026_12_12_600000_create_reviews_tables", Run: func(ctx context.Context) error {
	err := schema.Create(ctx, "reviews", func(t *schema.Blueprint) {
		t.ID()
		t.String("reviewable_type")
		t.String("reviewable_id")
		t.String("user_id").Nullable().Index()
		t.Text("review").Nullable()
		t.String("department").Default("default")
		t.Boolean("recommend").Default(false)
		t.Boolean("approved").Default(false)
		t.Timestamps()
		t.Index("reviewable_type", "reviewable_id")
	})
	if err != nil {
		return err
	}
	return schema.Create(ctx, "ratings", func(t *schema.Blueprint) {
		t.ID()
		t.ForeignID("review_id").Constrained().CascadeOnDelete()
		t.String("key")
		t.Integer("value")
		t.Timestamps()
		t.Unique("review_id", "key")
	})
}}}

// Criterion is a rated key of a department and its label (overall: "Overall Rating").
type Criterion struct {
	Key   string
	Label string
}

// Config is the review-rateable configuration.
type Config struct {
	MinRating int // REVIEW_RATEABLE_MIN_RATING, default 1
	MaxRating int // REVIEW_RATEABLE_MAX_RATING, default 5
	// ApproveByDefault approves new reviews that don't say (REVIEW_RATEABLE_APPROVED_REVIEW).
	ApproveByDefault bool
	// Departments lists the criteria each department rates. A review's ratings must use them.
	Departments map[string][]Criterion
}

// DefaultConfig returns ratings 1..5 and a default department rating overall, customer
// service, quality and price.
func DefaultConfig() Config {
	return Config{MinRating: 1, MaxRating: 5, Departments: map[string][]Criterion{
		"default": {
			{"overall", "Overall Rating"},
			{"customer_service", "Customer Service Rating"},
			{"quality", "Quality Rating"},
			{"price", "Price Rating"},
		},
	}}
}

// Package installs the migration and the configuration.
type Package struct {
	configure []func(cfg *Config)
	config    Config
}

// New returns the package; configure runs after the environment is read.
func New(configure ...func(cfg *Config)) *Package { return &Package{configure: configure} }

func (p *Package) Register(app *laravel.Registrar) error {
	env := app.Env()
	cfg := DefaultConfig()
	cfg.MinRating = env.Int("REVIEW_RATEABLE_MIN_RATING", cfg.MinRating)
	cfg.MaxRating = env.Int("REVIEW_RATEABLE_MAX_RATING", cfg.MaxRating)
	cfg.ApproveByDefault = env.Bool("REVIEW_RATEABLE_APPROVED_REVIEW", false)
	for _, c := range p.configure {
		c(&cfg)
	}
	if cfg.MinRating > cfg.MaxRating {
		return fmt.Errorf("reviewrateable: min rating %d is above max rating %d", cfg.MinRating, cfg.MaxRating)
	}
	p.config = cfg
	app.Migrations(Migrations...)
	app.Services(p)
	return nil
}

// From returns the registered package.
func From(ctx context.Context) *Package { return laravel.ServicesOf[*Package](ctx) }

// Config returns the configuration in use.
func (p *Package) Config() Config { return p.config }

// Input is a review to add or the fields to change.
type Input struct {
	UserID     *string
	Review     *string
	Department string // default "default"
	Recommend  bool
	Approved   *bool          // nil = Config.ApproveByDefault on add, unchanged on update
	Ratings    map[string]int // criterion key → value
}

// ErrInvalid wraps every rejected input: unknown department or key, value out of range.
var ErrInvalid = errors.New("reviewrateable: invalid review")

func (p *Package) check(in Input) (string, error) {
	department := in.Department
	if department == "" {
		department = "default"
	}
	criteria, ok := p.config.Departments[department]
	if !ok {
		return "", fmt.Errorf("%w: unknown department %q", ErrInvalid, department)
	}
	for key, v := range in.Ratings {
		if !slices.ContainsFunc(criteria, func(c Criterion) bool { return c.Key == key }) {
			return "", fmt.Errorf("%w: %q is not rated in department %q", ErrInvalid, key, department)
		}
		if v < p.config.MinRating || v > p.config.MaxRating {
			return "", fmt.Errorf("%w: %s = %d is outside %d..%d", ErrInvalid, key, v, p.config.MinRating, p.config.MaxRating)
		}
	}
	return department, nil
}

// AddReview stores a review of s with its ratings.
func AddReview(ctx context.Context, s Subject, in Input) (Review, error) {
	p := From(ctx)
	department, err := p.check(in)
	if err != nil {
		return Review{}, err
	}
	r := Review{ReviewableType: s.Table, ReviewableID: s.ID, UserID: in.UserID, Review: in.Review,
		Department: department, Recommend: in.Recommend, Approved: p.config.ApproveByDefault}
	if in.Approved != nil {
		r.Approved = *in.Approved
	}
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if err := model.Create(ctx, &r); err != nil {
			return err
		}
		return setRatings(ctx, &r, in.Ratings)
	})
	return r, err
}

// UpdateReview changes a review's text, department, recommendation, approval (when set) and
// ratings: the given keys are set, the others kept.
func UpdateReview(ctx context.Context, id int64, in Input) (Review, error) {
	p := From(ctx)
	department, err := p.check(in)
	if err != nil {
		return Review{}, err
	}
	r, err := Find(ctx, id)
	if err != nil {
		return r, err
	}
	values := db.Values{"review": in.Review, "department": department, "recommend": in.Recommend}
	if in.Approved != nil {
		values["approved"] = *in.Approved
	}
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if err := model.Update(ctx, &r, values); err != nil {
			return err
		}
		return setRatings(ctx, &r, in.Ratings)
	})
	return r, err
}

func setRatings(ctx context.Context, r *Review, ratings map[string]int) error {
	keys := make([]string, 0, len(ratings))
	for k := range ratings {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, key := range keys {
		i := slices.IndexFunc(r.Ratings, func(x Rating) bool { return x.Key == key })
		if i >= 0 {
			if err := model.Update(ctx, &r.Ratings[i], db.Values{"value": ratings[key]}); err != nil {
				return err
			}
			continue
		}
		x := Rating{ReviewID: r.ID, Key: key, Value: ratings[key]}
		if err := model.Create(ctx, &x); err != nil {
			return err
		}
		r.Ratings = append(r.Ratings, x)
	}
	return nil
}

// Find returns a review with its ratings.
func Find(ctx context.Context, id int64) (Review, error) {
	return model.Query[Review]().With("ratings").WhereEq("id", id).First(ctx)
}

// Approve approves or unapproves a review.
func Approve(ctx context.Context, id int64, approved bool) error {
	_, err := model.Query[Review]().WhereEq("id", id).Update(ctx, db.Values{"approved": approved})
	return err
}

// DeleteReview deletes a review and its ratings.
func DeleteReview(ctx context.Context, id int64) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if _, err := model.Query[Rating]().WhereEq("review_id", id).Delete(ctx); err != nil {
			return err
		}
		_, err := model.Query[Review]().WhereEq("id", id).Delete(ctx)
		return err
	})
}

// Filter narrows Reviews and the averages.
type Filter struct {
	Approved   *bool  // nil = every review
	Department string // "" = every department
}

// Approved is the filter of approved reviews, the one the averages usually want.
func Approved() Filter { t := true; return Filter{Approved: &t} }

// Query returns the reviews of s matching f, with their ratings, newest first.
func Query(s Subject, f Filter) *model.Builder[Review] {
	q := model.Query[Review]().With("ratings").WhereEq("reviewable_type", s.Table).WhereEq("reviewable_id", s.ID)
	if f.Approved != nil {
		q = q.WhereEq("approved", *f.Approved)
	}
	if f.Department != "" {
		q = q.WhereEq("department", f.Department)
	}
	return q.OrderByDesc("created_at").OrderByDesc("id")
}

// Reviews lists the reviews of s matching f, with their ratings, newest first.
func Reviews(ctx context.Context, s Subject, f Filter) ([]Review, error) { return Query(s, f).Get(ctx) }

// Count counts the reviews of s matching f.
func Count(ctx context.Context, s Subject, f Filter) (int, error) {
	q := model.Query[Review]().WhereEq("reviewable_type", s.Table).WhereEq("reviewable_id", s.ID)
	if f.Approved != nil {
		q = q.WhereEq("approved", *f.Approved)
	}
	if f.Department != "" {
		q = q.WhereEq("department", f.Department)
	}
	return q.Count(ctx)
}

// AverageRating is the mean value given to key ("" = every key, the overall average) by the
// reviews of s matching f. ok is false when no rating matched.
func AverageRating(ctx context.Context, s Subject, key string, f Filter) (avg float64, ok bool, err error) {
	reviews, err := Reviews(ctx, s, f)
	if err != nil {
		return 0, false, err
	}
	sum, n := 0, 0
	for _, r := range reviews {
		for _, x := range r.Ratings {
			if key == "" || x.Key == key {
				sum, n = sum+x.Value, n+1
			}
		}
	}
	if n == 0 {
		return 0, false, nil
	}
	return float64(sum) / float64(n), true, nil
}

// Averages is the mean value of each key over the reviews of s matching f.
func Averages(ctx context.Context, s Subject, f Filter) (map[string]float64, error) {
	reviews, err := Reviews(ctx, s, f)
	if err != nil {
		return nil, err
	}
	sum, n := map[string]int{}, map[string]int{}
	for _, r := range reviews {
		for _, x := range r.Ratings {
			sum[x.Key] += x.Value
			n[x.Key]++
		}
	}
	avg := make(map[string]float64, len(sum))
	for k := range sum {
		avg[k] = float64(sum[k]) / float64(n[k])
	}
	return avg, nil
}

// Distribution counts how many ratings of key each value got (key "" = every key), over the
// reviews of s matching f.
func Distribution(ctx context.Context, s Subject, key string, f Filter) (map[int]int, error) {
	reviews, err := Reviews(ctx, s, f)
	if err != nil {
		return nil, err
	}
	out := map[int]int{}
	for _, r := range reviews {
		for _, x := range r.Ratings {
			if key == "" || x.Key == key {
				out[x.Value]++
			}
		}
	}
	return out, nil
}
