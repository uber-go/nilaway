# Reading NilAway diagnostics

In an empty directory, create a Go module and a subdirectory for the `users` package:

```sh
go mod init example.com/shop
mkdir users
```

Save the following two files in the module:

`users/users.go`:

```go
package users

type User struct{ Name string }

func Lookup(id int) *User {
	if id == 0 {
		return nil
	}
	return &User{Name: "Ada"}
}
```

`shop.go`:

```go
package shop

import "example.com/shop/users"

func name(found bool) string {
	var user *users.User
	if found {
		user = &users.User{Name: "Ada"}
	}
	return user.Name
}

func greeting(id int) string {
	return "Hello, " + users.Lookup(id).Name
}
```

Run `nilaway -include-pkgs="example.com/shop" ./...` from the module root.
The excerpts below omit the full paths and diagnostic headings.

## Conditional initialization

When `found` is false, `user` still has its zero value, `nil`.

```text
shop.go:10:9: unassigned variable `user` accessed field `Name`
```

Return early when `!found` or check `user != nil` before accessing `Name`.

## A nil result from another package

`greeting(0)` calls `users.Lookup(0)`, which returns `nil`. NilAway connects the return
statement in `users` to the field access in `shop`:

```text
users/users.go:7:10: literal `nil` returned from `Lookup()` in position 0
shop.go:14:21: result 0 of `Lookup()` accessed field `Name`
```

Save the result of `users.Lookup(id)` and handle the missing user before reading `Name`.
