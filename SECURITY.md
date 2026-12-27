# Security

Report a vulnerability through GitHub's private reporting on this repository ("Report a vulnerability" under Security), not
in an issue.

What matters most here: a checkout that makes `scrinia index` run its code, read or write files outside the checkout and
`SCRINIA_HOME`, or use memory past `-memory`; a library that is read without matching its lock file's hash, or whose code is
run; a private library's name sent to a public server although a setting names it private; and a secret from a settings file shown in an answer.
