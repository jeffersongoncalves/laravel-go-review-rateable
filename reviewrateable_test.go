package reviewrateable_test

import (
	"errors"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"

	rr "github.com/jeffersongoncalves/laravel-go-review-rateable"
)

func newApp(t *testing.T, env map[string]string) *laraveltest.Client {
	t.Helper()
	env["DATABASE_URL"] = "sqlite::memory:"
	return laraveltest.New(t, laravel.Options{
		Drivers: []db.Driver{sqlite.Driver},
		Packages: []laravel.Package{rr.New(func(c *rr.Config) {
			c.Departments["sales"] = []rr.Criterion{{Key: "speed", Label: "Speed"}}
		})},
	}, laraveltest.Env(env), laraveltest.RefreshDatabase)
}

func ptr[T any](v T) *T { return &v }

func TestAddUpdateAndAverages(t *testing.T) {
	client := newApp(t, map[string]string{})
	ctx := client.Context()
	product := rr.Of("products", 7)

	a, err := rr.AddReview(ctx, product, rr.Input{UserID: ptr("1"), Review: ptr("great"), Recommend: true,
		Approved: ptr(true), Ratings: map[string]int{"overall": 5, "quality": 4}})
	if err != nil || a.Department != "default" || len(a.Ratings) != 2 {
		t.Fatalf("add = %+v, %v", a, err)
	}
	b, _ := rr.AddReview(ctx, product, rr.Input{Ratings: map[string]int{"overall": 2}}) // not approved by default
	if b.Approved {
		t.Fatal("approved by default")
	}
	_, _ = rr.AddReview(ctx, rr.Of("products", 8), rr.Input{Approved: ptr(true), Ratings: map[string]int{"overall": 1}})

	if avg, ok, _ := rr.AverageRating(ctx, product, "overall", rr.Approved()); !ok || avg != 5 {
		t.Fatalf("approved overall = %v %v", avg, ok)
	}
	if avg, _, _ := rr.AverageRating(ctx, product, "overall", rr.Filter{}); avg != 3.5 {
		t.Fatalf("all overall = %v", avg)
	}
	if avg, _, _ := rr.AverageRating(ctx, product, "", rr.Approved()); avg != 4.5 {
		t.Fatalf("overall of every key = %v", avg)
	}
	if _, ok, _ := rr.AverageRating(ctx, product, "price", rr.Filter{}); ok {
		t.Fatal("price has no ratings")
	}
	if n, _ := rr.Count(ctx, product, rr.Approved()); n != 1 {
		t.Fatalf("approved count = %d", n)
	}

	// Update keeps unlisted keys, changes listed ones, approves.
	b, err = rr.UpdateReview(ctx, b.ID, rr.Input{Approved: ptr(true), Ratings: map[string]int{"overall": 4, "price": 3}})
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := b.Rating("overall"); v != 4 || len(b.Ratings) != 2 || !b.Approved {
		t.Fatalf("updated = %+v", b)
	}
	avgs, _ := rr.Averages(ctx, product, rr.Approved())
	if avgs["overall"] != 4.5 || avgs["price"] != 3 || avgs["quality"] != 4 {
		t.Fatalf("averages = %v", avgs)
	}
	dist, _ := rr.Distribution(ctx, product, "overall", rr.Filter{})
	if dist[5] != 1 || dist[4] != 1 {
		t.Fatalf("distribution = %v", dist)
	}

	if err := rr.DeleteReview(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := rr.Reviews(ctx, product, rr.Filter{}); len(list) != 1 || list[0].ID != b.ID {
		t.Fatalf("after delete = %+v", list)
	}
}

func TestValidationAndDepartments(t *testing.T) {
	client := newApp(t, map[string]string{"REVIEW_RATEABLE_APPROVED_REVIEW": "true", "REVIEW_RATEABLE_MAX_RATING": "10"})
	ctx := client.Context()
	s := rr.Of("shops", "abc")
	for _, in := range []rr.Input{
		{Department: "nope"},
		{Ratings: map[string]int{"speed": 3}},   // not in default
		{Ratings: map[string]int{"overall": 0}}, // below min
		{Ratings: map[string]int{"overall": 11}},
	} {
		if _, err := rr.AddReview(ctx, s, in); !errors.Is(err, rr.ErrInvalid) {
			t.Fatalf("%+v accepted: %v", in, err)
		}
	}
	r, err := rr.AddReview(ctx, s, rr.Input{Department: "sales", Ratings: map[string]int{"speed": 9}})
	if err != nil || !r.Approved {
		t.Fatalf("sales = %+v, %v", r, err)
	}
	if list, _ := rr.Reviews(ctx, s, rr.Filter{Department: "sales"}); len(list) != 1 {
		t.Fatalf("by department = %d", len(list))
	}
	if err := rr.Approve(ctx, r.ID, false); err != nil {
		t.Fatal(err)
	}
	if n, _ := rr.Count(ctx, s, rr.Approved()); n != 0 {
		t.Fatalf("still approved")
	}
}
