package cache

// Package cache provides HTTP response caching for zen.
//
// It is an add-on with a one-way dependency, zen <- cache, so the core imports
// none of its types. The default store is in-memory; any backend can be used by
// implementing Store.
