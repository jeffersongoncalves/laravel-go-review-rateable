# Laravel Go Review Rateable

[![Release](https://img.shields.io/github/v/release/jeffersongoncalves/laravel-go-review-rateable?style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-review-rateable/releases)
[![Tests](https://img.shields.io/github/actions/workflow/status/jeffersongoncalves/laravel-go-review-rateable/tests.yml?branch=main&label=tests&style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-review-rateable/actions/workflows/tests.yml)
[![License](https://img.shields.io/github/license/jeffersongoncalves/laravel-go-review-rateable?style=flat-square)](LICENSE.md)

Reviews with ratings on several criteria for any model of a [Laravel for Go](https://go.laravel.com) app: a review with a text, a department, a recommendation and an approval flag, one rating per criterion, and averages per criterion, department or overall.

Go take on [codebyray/laravel-review-rateable](https://github.com/codebyray/laravel-review-rateable). Go has no model classes, so the reviewed model is a `Subject`: its table and its id. The table is the morph type stored in `reviews.reviewable_type`.

> Laravel for Go is in beta (0.x). This module follows it and may break with it until 1.0.

## Installation

```bash
go get github.com/jeffersongoncalves/laravel-go-review-rateable
```

```go
import rr "github.com/jeffersongoncalves/laravel-go-review-rateable"

laravel.Options{
	Packages: []laravel.Package{rr.New(func(c *rr.Config) {
		c.Departments["support"] = []rr.Criterion{{Key: "speed", Label: "Response Speed"}}
	})},
}
```

The package registers the `reviews` and `ratings` migration. Run `laravel migrate`.

| Env | Default | |
|---|---|---|
| `REVIEW_RATEABLE_MIN_RATING` | `1` | lowest rating value |
| `REVIEW_RATEABLE_MAX_RATING` | `5` | highest rating value |
| `REVIEW_RATEABLE_APPROVED_REVIEW` | `false` | approve new reviews that don't say |

`Config.Departments` lists the criteria each department rates. The `default` department rates `overall`, `customer_service`, `quality` and `price`; a review may only rate its department's criteria.

## Usage

```go
product := rr.Of("products", p.ID)
text := "Great value"
r, err := rr.AddReview(ctx, product, rr.Input{
	UserID: &userID, Review: &text, Recommend: true,
	Ratings: map[string]int{"overall": 5, "quality": 4},
}) // rr.ErrInvalid for an unknown department or key, or a value out of range

r, err = rr.UpdateReview(ctx, r.ID, rr.Input{Review: &text, Ratings: map[string]int{"price": 3}}) // other keys kept
err = rr.Approve(ctx, r.ID, true)
err = rr.DeleteReview(ctx, r.ID)

reviews, err := rr.Reviews(ctx, product, rr.Approved())           // with ratings, newest first
reviews, err = rr.Query(product, rr.Filter{Department: "support"}).Limit(10).Get(ctx)
n, err := rr.Count(ctx, product, rr.Approved())

avg, ok, err := rr.AverageRating(ctx, product, "overall", rr.Approved()) // ok false = no ratings
avg, ok, err = rr.AverageRating(ctx, product, "", rr.Approved())         // every key: overall average
avgs, err := rr.Averages(ctx, product, rr.Filter{Department: "support"})  // key → average
dist, err := rr.Distribution(ctx, product, "overall", rr.Approved())      // value → count

v, ok := r.Rating("quality")
mean := r.Average()
```

`UpdateReview` replaces the text, department and recommendation, changes the approval only when `Approved` is set, and sets the listed ratings while keeping the others.

## Differences from the PHP package

- Averages that PHP returns as `null` come back with `ok == false`; errors come back as `error`.
- The user is an id (`UserID`), not a relationship: load the user yourself.

## Testing

```bash
go test ./...
```

## License

MIT. See [LICENSE.md](LICENSE.md).
