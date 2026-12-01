# funcfind

<p align="center">
  <img width="256" height="256" alt="go-gopher-detective-readme-removebg-preview" src="https://github.com/user-attachments/assets/187ba893-f09d-4c07-9b30-00dfb879dbbf" />
</p>

funcfind shows you where a function in a C or Python codebase is defined, every place that references it, the chain of callers that leads to it, and the commits that changed it.

## Install

You need Go and a C compiler. On macOS, run `xcode-select --install` if you don't have one.

```
go install github.com/anmaciel1/function-finder/cmd/funcfind@latest
```

The binary is placed in `~/go/bin`. Add that folder to your PATH so you can run `funcfind` from anywhere:

```
echo 'export PATH="$HOME/go/bin:$PATH"' >> ~/.zshrc
source ~/.zshrc
```

## Usage

Run it from the root of the project you want to explore, or give it the path.

```
funcfind                          browse every function in the current folder
funcfind parse_args               open a function by name
funcfind ~/code/redis dictAdd     look in another folder
funcfind . main.c:clamp           pick a function in a specific file
funcfind . User.save --print      print the result instead of opening the interface
```

A query can be a plain name, `Class.method`, a full dotted name such as `app.models.User.save`, or `file:name`. If it matches several functions, you get a list to pick from.

| Flag | Effect |
|---|---|
| `--print` | print the result as text |
| `--exact` | hide matches that were found by name only |
| `--depth N` | how many levels of callers to print (default 8) |

## Keys

| Key | Action |
|---|---|
| type, ↑ ↓, enter | filter, move, open |
| tab or 1 to 4 | switch between Definition, References, Callers and History |
| enter or → | expand a caller |
| ← | collapse a caller |
| e | show or hide name only matches |
| / or esc | back to search |
| q | quit |

## Limits

Calls written inside C macros are not detected. In Python, a call like `obj.save()` where the type of `obj` is unknown is matched by name and marked with `?`. History uses `git log -L` and only covers files that have been committed.
