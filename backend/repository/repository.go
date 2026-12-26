// Package repository reads the files of the content from a git repository, and proposes changes
// to them in a branch. It speaks the protocol of git over HTTP by itself: nothing of a repository
// is executed or checked out, and its hooks, filters and submodules mean nothing here.
package repository

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/go-git/go-billy/v5/osfs"
	git "github.com/go-git/go-git/v5"
	gitconfig "github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/client"
	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"
	"github.com/go-git/go-git/v5/storage/filesystem"

	"app/api"
	"app/engine/modelcode"
	"app/engine/network"
	"app/tenant"
)

const (
	// timeout is for reading a repository, or for writing a branch.
	timeout = time.Minute
	// largest is what comes over the network, already compressed.
	largest = 64 << 20
	// longestFile is more than any file of the content may have.
	longestFile = 1 << 20
)

type guardKey struct{}

// The library has one list of protocols for the whole process, so the guard of each call comes
// in its context. There is no way to a file, nor to SSH, whose keys and hosts would be the ones
// of the server.
func init() {
	reached := network.Limit(&http.Transport{
		DialContext:         dial,
		DisableKeepAlives:   true,
		TLSHandshakeTimeout: 10 * time.Second,
	}, largest)
	guarded := githttp.NewClientWithOptions(&http.Client{Transport: reached}, &githttp.ClientOptions{RedirectPolicy: githttp.NoFollowRedirects})
	client.Protocols = map[string]transport.Transport{"https": guarded, "http": guarded}
}

// Address is where a repository is, and how to enter.
type Address struct {
	URL, Branch, Folder string
	Username, Token     string
}

var branch = regexp.MustCompile(`\A[A-Za-z0-9][A-Za-z0-9._/-]{0,199}\z`)

// IsBranch is stricter than git, so that a name never means something else in it.
func IsBranch(name string) bool {
	return branch.MatchString(name) && plumbing.NewBranchReferenceName(name).Validate() == nil
}

// IsFolder tells whether a text is a folder inside of a repository. Empty is its root.
func IsFolder(name string) bool {
	return name == "" || len(name) <= 200 && path.Clean(name) == name && !path.IsAbs(name) && !strings.HasPrefix(name, "..") &&
		!strings.Contains(name, `\`) && !slices.Contains(strings.Split(strings.ToLower(name), "/"), ".git")
}

// Check refuses an address when somebody saves it.
func Check(ctx context.Context, guard *network.Guard, text string) error {
	parsed, err := url.Parse(text)
	switch {
	case err != nil || parsed.Hostname() == "" || len(text) > 2048 || strings.ContainsAny(text, " \t\r\n"):
		return refuse("url", "That does not look like the address of a repository.")
	case parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "":
		return refuse("url", "Put the token in its own field, and not in the address.")
	case parsed.Scheme != "https" && (parsed.Scheme != "http" || guard.BlockPrivate):
		return refuse("url", "The address of a repository begins with https://.")
	case guard.CheckHost(ctx, parsed.Hostname()) != nil:
		return refuse("url", "The address is in a private or reserved network.")
	}

	return nil
}

func refuse(field, message string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.RepositoryInvalid, message, map[string]string{"field": field})
}

// Checkout is the last commit of a branch. Close it when it is done.
type Checkout struct {
	Commit  string
	at      Address
	stored  *store
	git     *git.Repository
	tree    plumbing.Hash
	managed modelcode.Set
	folder  string // on the disk
	guard   *network.Guard
	end     func() // of its turn
}

func (c *Checkout) Close() {
	os.RemoveAll(c.folder)
	c.end()
}

// Open reads the last commit of the branch, and none before it.
func Open(ctx context.Context, guard *network.Guard, at Address, managed modelcode.Set) (*Checkout, error) {
	end, err := atOnce.take(ctx, tenant.Organization(ctx).ID)
	if err != nil {
		return nil, err
	}
	folder, err := os.MkdirTemp("", "mad-dash-git-*")
	if err != nil {
		end()

		return nil, err
	}
	c := &Checkout{at: at, managed: managed, folder: folder, guard: guard, end: end}
	c.stored = &store{Storage: filesystem.NewStorage(osfs.New(folder), cache.NewObjectLRU(8*cache.MiByte)), folder: folder}
	if err := c.fetch(ctx); err != nil {
		c.Close()

		return nil, err
	}

	return c, nil
}

func (c *Checkout) fetch(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(context.WithValue(ctx, guardKey{}, c.guard), timeout)
	defer cancel()
	name := plumbing.NewBranchReferenceName(c.at.Branch)
	found, err := git.CloneContext(ctx, c.stored, nil, &git.CloneOptions{
		URL: c.at.URL, Auth: c.at.auth(), ReferenceName: name, SingleBranch: true, Depth: 1, Tags: git.NoTags,
	})
	if c.stored.refuse {
		return refuse("url", "The repository is too large. Keep the content in one of its own.")
	}
	if err != nil {
		return explain(err)
	}
	head, err := found.Head()
	if err != nil {
		return explain(err)
	}
	commit, err := found.CommitObject(head.Hash())
	if err != nil {
		return explain(err)
	}
	c.git, c.Commit, c.tree = found, head.Hash().String(), commit.TreeHash

	return nil
}

func (a Address) auth() transport.AuthMethod {
	if a.Token == "" {
		return nil
	}
	name := a.Username
	if name == "" {
		name = "token" // the ones that only read the token still want a name
	}

	return &githttp.BasicAuth{Username: name, Password: a.Token}
}

// explain says what somebody can mend. The rest of what went wrong may have the address or the
// answer of a server in it, so it only says that it went wrong.
func explain(err error) error {
	reason, message := "unreachable", "The repository did not answer as one. Check the address."
	switch {
	case errors.Is(err, transport.ErrAuthenticationRequired), errors.Is(err, transport.ErrAuthorizationFailed):
		reason, message = "refused", "The repository refused the token."
	case errors.Is(err, transport.ErrRepositoryNotFound):
		reason, message = "not_found", "There is no such repository, or the token does not open it."
	case errors.Is(err, transport.ErrEmptyRemoteRepository):
		reason, message = "empty", "The repository has no commit yet. Make the first one there."
	case errors.Is(err, plumbing.ErrReferenceNotFound), errors.As(err, new(git.NoMatchingRefSpecError)):
		reason, message = "no_branch", "The repository does not have this branch."
	case errors.Is(err, context.DeadlineExceeded):
		reason, message = "timeout", "The repository took too long."
	}

	slog.Warn("A repository could not be used.", "reason", reason, "error", err)

	return api.Fail(http.StatusBadGateway, api.RepositoryUnavailable, message, map[string]string{"reason": reason})
}

// Files are the ones of the content. A link to another file is not one.
func (c *Checkout) Files() (modelcode.Files, error) {
	found, err := c.find()
	if err != nil {
		return nil, err
	}
	texts := map[string]string{}
	for name, entry := range found {
		file, err := object.GetBlob(c.stored, entry)
		if err != nil {
			return nil, err
		}
		if file.Size > longestFile {
			return nil, refuse("folder", fmt.Sprintf("%s is too large to be a file of the content.", name))
		}
		reader, err := file.Reader()
		if err != nil {
			return nil, err
		}
		var text strings.Builder
		_, err = io.Copy(&text, reader)
		if err := errors.Join(err, reader.Close()); err != nil {
			return nil, err
		}
		texts[name] = text.String()
	}

	return c.managed.Take(texts)
}

// find gives the blob of each file that may be one of the content.
func (c *Checkout) find() (map[string]plumbing.Hash, error) {
	root, err := object.GetTree(c.stored, c.tree)
	if err != nil {
		return nil, err
	}
	if c.at.Folder != "" {
		if root, err = root.Tree(c.at.Folder); errors.Is(err, object.ErrDirectoryNotFound) {
			return nil, nil // the first proposal makes it
		} else if err != nil {
			return nil, err
		}
	}
	found := map[string]plumbing.Hash{}
	collect := func(tree *object.Tree, in string) {
		for _, entry := range tree.Entries {
			if name := path.Join(in, entry.Name); entry.Mode.IsRegular() || entry.Mode == filemode.Executable {
				if c.managed.Has(name) {
					found[name] = entry.Hash
				}
			}
		}
	}
	collect(root, "")
	for _, folder := range c.managed.Folders {
		tree, err := root.Tree(folder)
		if errors.Is(err, object.ErrDirectoryNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		collect(tree, folder)
	}

	return found, nil
}

// Proposal is a new branch with one commit.
type Proposal struct {
	Branch, Message string
	Author, Email   string
	At              time.Time
}

// Propose writes the files to a new branch over the commit that was read, and tells how many are
// not the same. It never writes to the branch that was read: whoever reviews it merges.
func (c *Checkout) Propose(ctx context.Context, proposal Proposal, before, files modelcode.Files) (commit string, changed int, err error) {
	if !IsBranch(proposal.Branch) || proposal.Branch == c.at.Branch {
		return "", 0, refuse("branch", "Choose another name: this one is not for proposals.")
	}
	changes := &node{}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if text := files[name]; before[name] != text {
			changes.put(path.Join(c.at.Folder, name), &text)
			changed++
		}
	}
	for name := range before {
		if _, kept := files[name]; !kept {
			changes.put(path.Join(c.at.Folder, name), nil)
			changed++
		}
	}
	if changed == 0 {
		return "", 0, api.Fail(http.StatusUnprocessableEntity, api.RepositoryInvalid, "The repository already has everything as it is here.", map[string]string{"reason": "nothing_to_propose"})
	}
	tree, _, err := c.write(c.tree, changes)
	if err != nil {
		return "", 0, err
	}
	who := object.Signature{Name: proposal.Author, Email: proposal.Email, When: proposal.At}
	made := &object.Commit{Author: who, Committer: who, Message: proposal.Message, TreeHash: tree, ParentHashes: []plumbing.Hash{plumbing.NewHash(c.Commit)}}
	hash, err := c.store(made.Encode)
	if err != nil {
		return "", 0, err
	}
	name := plumbing.NewBranchReferenceName(proposal.Branch)
	if err := c.stored.SetReference(plumbing.NewHashReference(name, hash)); err != nil {
		return "", 0, err
	}

	ctx, cancel := context.WithTimeout(context.WithValue(ctx, guardKey{}, c.guard), timeout)
	defer cancel()
	// Without the + of a forced one, a branch that somebody already has is refused.
	err = c.git.PushContext(ctx, &git.PushOptions{
		RemoteName: git.DefaultRemoteName, Auth: c.at.auth(), RefSpecs: []gitconfig.RefSpec{gitconfig.RefSpec(name + ":" + name)},
	})
	if err != nil {
		return "", 0, explain(err)
	}

	return hash.String(), changed, nil
}

// node is a folder with what changes in it.
type node struct {
	files   map[string]*string // nil for one that goes away
	folders map[string]*node
}

func (n *node) put(name string, text *string) {
	folder, rest, nested := strings.Cut(name, "/")
	if !nested {
		if n.files == nil {
			n.files = map[string]*string{}
		}
		n.files[name] = text

		return
	}
	if n.folders == nil {
		n.folders = map[string]*node{}
	}
	if n.folders[folder] == nil {
		n.folders[folder] = &node{}
	}
	n.folders[folder].put(rest, text)
}

// write makes the tree that has the changes, and leaves everything else as it was. A folder with
// nothing left does not exist in git.
func (c *Checkout) write(old plumbing.Hash, changes *node) (hash plumbing.Hash, empty bool, err error) {
	entries := map[string]object.TreeEntry{}
	if !old.IsZero() {
		tree, err := object.GetTree(c.stored, old)
		if err != nil {
			return hash, false, err
		}
		for _, entry := range tree.Entries {
			entries[entry.Name] = entry
		}
	}
	for name, text := range changes.files {
		if text == nil {
			delete(entries, name)

			continue
		}
		blob, err := c.store(func(o plumbing.EncodedObject) error {
			o.SetType(plumbing.BlobObject)
			writer, err := o.Writer()
			if err != nil {
				return err
			}
			_, err = writer.Write([]byte(*text))

			return errors.Join(err, writer.Close())
		})
		if err != nil {
			return hash, false, err
		}
		entries[name] = object.TreeEntry{Name: name, Mode: filemode.Regular, Hash: blob}
	}
	for name, folder := range changes.folders {
		before := plumbing.ZeroHash
		if entry := entries[name]; entry.Mode == filemode.Dir {
			before = entry.Hash
		}
		after, gone, err := c.write(before, folder)
		if err != nil {
			return hash, false, err
		}
		delete(entries, name)
		if !gone {
			entries[name] = object.TreeEntry{Name: name, Mode: filemode.Dir, Hash: after}
		}
	}

	tree := &object.Tree{Entries: slices.Collect(maps.Values(entries))}
	sort.Sort(object.TreeEntrySorter(tree.Entries))
	hash, err = c.store(tree.Encode)

	return hash, len(tree.Entries) == 0, err
}

func (c *Checkout) store(encode func(plumbing.EncodedObject) error) (plumbing.Hash, error) {
	o := c.stored.NewEncodedObject()
	if err := encode(o); err != nil {
		return plumbing.ZeroHash, err
	}

	return c.stored.SetEncodedObject(o)
}
