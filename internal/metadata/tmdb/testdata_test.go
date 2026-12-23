package tmdb

const (
	matrixDetail = `{
		"id": 603,
		"imdb_id": "tt0133093",
		"title": "The Matrix",
		"original_title": "The Matrix",
		"overview": "Set in the 22nd century, The Matrix tells the story of a computer hacker.",
		"tagline": "Welcome to the Real World.",
		"status": "Released",
		"release_date": "1999-03-30",
		"vote_average": 8.2,
		"poster_path": "/f89U3ADr1oiB1s9GkdPOEpXUk5H.jpg",
		"backdrop_path": "/ByDf0zjLSumz1MP1cDEo2JmHkrn.jpg",
		"production_countries": [{"iso_3166_1": "US", "name": "United States of America"}],
		"release_dates": {"results": [{"iso_3166_1": "US", "release_dates": [{"certification": "R", "type": 3}]}]},
		"credits": {
			"cast": [
				{"id": 6384, "name": "Keanu Reeves", "character": "Thomas A. Anderson", "order": 0, "profile_path": "/keanu.jpg"},
				{"id": 2975, "name": "Laurence Fishburne", "character": "Morpheus", "order": 1}
			],
			"crew": [
				{"id": 9339, "name": "Lana Wachowski", "job": "Director", "department": "Directing"},
				{"id": 1254, "name": "Bill Pope", "job": "Director of Photography", "department": "Camera"}
			]
		}
	}`

	breakingBadDetail = `{
		"id": 1396,
		"name": "Breaking Bad",
		"original_name": "Breaking Bad",
		"overview": "A high school chemistry teacher turns to a life of crime.",
		"tagline": "Change the equation.",
		"status": "Ended",
		"first_air_date": "2008-01-20",
		"last_air_date": "2013-09-29",
		"in_production": false,
		"vote_average": 8.9,
		"poster_path": "/ggFHVNu6YYI5L9pCfOacjizRGt.jpg",
		"backdrop_path": "/tsRy63Mu5cu8etL1X7ZLyf7UP1M.jpg",
		"production_countries": [{"iso_3166_1": "US", "name": "United States of America"}],
		"external_ids": {"imdb_id": "tt0903747", "tvdb_id": 81189},
		"content_ratings": {"results": [{"iso_3166_1": "US", "rating": "TV-MA"}]},
		"credits": {
			"cast": [{"id": 17419, "name": "Bryan Cranston", "character": "Walter White", "order": 0}],
			"crew": [{"id": 66633, "name": "Vince Gilligan", "job": "Writer", "department": "Writing"}]
		}
	}`

	breakingBadSeasonOne = `{
		"id": 3572,
		"name": "Season 1",
		"overview": "High school chemistry teacher Walter White's life is suddenly transformed.",
		"air_date": "2008-01-20",
		"season_number": 1,
		"poster_path": "/1BP4xYv9ZG4ZVHkL7ocOziBbSYH.jpg",
		"vote_average": 8.3
	}`

	breakingBadSpecials = `{
		"id": 3577,
		"name": "Specials",
		"overview": "",
		"air_date": "2009-02-17",
		"season_number": 0,
		"poster_path": "/40dT79mDEZwXkQiZNBgSaydQFDP.jpg"
	}`

	breakingBadPilot = `{
		"id": 62085,
		"name": "Pilot",
		"overview": "A chemistry teacher is diagnosed with terminal lung cancer.",
		"air_date": "2008-01-20",
		"season_number": 1,
		"episode_number": 1,
		"vote_average": 8.4,
		"still_path": "/ydlY3iPfeOAvu8gVqrxPoMvzNCn.jpg",
		"external_ids": {"imdb_id": "tt0959621"}
	}`

	configuration = `{
		"images": {
			"base_url": "http://image.tmdb.org/t/p/",
			"secure_base_url": "https://image.tmdb.org/t/p/",
			"poster_sizes": ["w185", "w342", "w500", "w780", "original"],
			"backdrop_sizes": ["w300", "w780", "w1280", "original"],
			"still_sizes": ["w92", "w185", "w300", "original"]
		}
	}`
)

const (
	trendingMovies = `{
		"page": 1,
		"results": [
			{
				"id": 603,
				"media_type": "movie",
				"title": "The Matrix",
				"overview": "Set in the 22nd century, The Matrix tells the story of a computer hacker.",
				"release_date": "1999-03-30",
				"vote_average": 8.2,
				"poster_path": "/f89U3ADr1oiB1s9GkdPOEpXUk5H.jpg",
				"backdrop_path": "/ByDf0zjLSumz1MP1cDEo2JmHkrn.jpg"
			},
			{"id": 604, "media_type": "movie", "title": "The Matrix Reloaded", "release_date": ""}
		],
		"total_pages": 1,
		"total_results": 2
	}`

	trendingShows = `{
		"page": 1,
		"results": [
			{
				"id": 1396,
				"media_type": "tv",
				"name": "Breaking Bad",
				"overview": "A high school chemistry teacher turns to a life of crime.",
				"first_air_date": "2008-01-20",
				"vote_average": 8.9,
				"poster_path": "/ggFHVNu6YYI5L9pCfOacjizRGt.jpg"
			}
		],
		"total_pages": 1,
		"total_results": 1
	}`
)

var details = map[string]string{
	"/3/trending/movie/week":        trendingMovies,
	"/3/trending/tv/week":           trendingShows,
	"/3/search/movie":               trendingMovies,
	"/3/search/tv":                  trendingShows,
	"/3/discover/movie":             trendingMovies,
	"/3/discover/tv":                trendingShows,
	"/3/configuration":              configuration,
	"/3/movie/603":                  matrixDetail,
	"/3/tv/1396":                    breakingBadDetail,
	"/3/tv/1396/season/0":           breakingBadSpecials,
	"/3/tv/1396/season/1":           breakingBadSeasonOne,
	"/3/tv/1396/season/1/episode/1": breakingBadPilot,
}
