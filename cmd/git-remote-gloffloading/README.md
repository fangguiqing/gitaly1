# git-remote-gloffloading

This binary is a remote helper for Git.

See https://git-scm.com/docs/gitremote-helpers for more information and
background about helpers.

The naming convention required by Git is git-remote-<transport> where
transport is the protocol section of the helper. Thus, in order to use
this remote helper we need to add a remote with a path that looks like:
gloffloading://bucketname/...
