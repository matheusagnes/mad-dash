// Package engine holds everything that turns a model and a question into SQL, and
// rows into charts. It is plain Go: no package below it may import the framework or
// the application, so a breaking framework release never reaches it.
package engine
