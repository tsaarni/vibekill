# Use a decision model effectively

`vibekill decide` asks a model whether one statement is true for each function of a project. Use it to choose what to read when there is too much code to read all of it. If the code is short enough to read, such as a small change, read it yourself.

**Use it only for questions that a deterministic tool cannot answer**, because the answer depends on what the code means. If `grep`, a parser, a linter or another `vibekill` command can find the answer, use that: it is free and does not guess.

It sends the code to Google, costs money and needs `GEMINI_API_KEY`. Ask the user before the first run in a repository.

## Steps

1. Choose a [ready question](#ready-questions), or write a statement about one specific thing that the code does:

   ```sh
   vibekill decide -dry-run -view function -statement "The function decides whether a customer gets a discount."
   ```

2. Check the cost that `-dry-run` prints. It sends nothing. Then run the command without it.
3. Read the matches, the highest scores first. The scores are guesses: some matches are wrong and some code is missed, so no match does not prove that there is none.
4. Compare the directories in the table of matches. If one differs from its neighbours, find the reason.
5. If the wrong code matches, describe what should and should not match with `-true-when` and `-false-when`. If nothing fits, use other words.

## What to ask

The model sees one piece of code at a time, without its file name or the rest of the project. Ask only what that piece alone can answer.

| To find | Use |
|---|---|
| What code means or is for, such as "The function decides whether a customer gets a discount." | `vibekill decide` |
| A name, a flag or other fixed text | `grep` |
| Similar code | `vibekill check -v -only reuse` |
| The users of a directory | `vibekill deps <directory>` |
| Documentation that does not match the code | Your own reading |

`-view` sets what one piece is: a `function` with its comment, a `comment` with its function, a `test`, a `section` of a Markdown file, or a whole `file`. Use `file` only for what no single function shows, because it misses more.

## What it costs

You pay for the text that is sent. One question about 1000 functions costs 2 to 3 cents, and each further question in the same run adds about 1 cent. A separate run sends the code again, so ask the questions that you need about the same code in one run. Repeat `-config` to use several files. To pay less, name the directories to ask about, or use `-diff` to ask only about changed code.

## Ready questions

The directory `questions` of this skill has a file for each reason to ask. Choose the questions that you need with `-only`, separated by commas. Without it, a run asks all questions of the file, which costs more and gives more matches to read:

```sh
vibekill decide -config <directory of this skill>/questions/errors.yaml -only errors-hidden-failure -dry-run
```

If several questions match the same code, it is listed first.

**[architecture.yaml](questions/architecture.yaml)**: see which part of the project does what

| Question | What it finds | What to do with the matches |
|---|---|---|
| `architecture-io-activity` | Functions that use files, other programs or the network themselves | Read the table as a map of the project. |

**[security.yaml](questions/security.yaml)**: see what an attacker could reach or misuse

| Question | What it finds | What to do with the matches |
|---|---|---|
| `security-entry-point` | Functions where data that an outsider controls enters the program | Read each one, and check that the data is checked before it is used. |
| `security-authentication` | Functions that establish, check or end the identity of a user or another system | Review them together. A match in an unexpected directory can be a second way to log in. |
| `security-access-rule` | Functions that decide whether a request, a user or a resource is allowed | Read each one, and check what it returns if something is missing. Use the table to find decisions in the wrong directory. |
| `security-allow-by-default` | Functions that allow something when information is missing or an error occurs | Many are intended, such as an empty list that means "no restriction". Check that the documentation says so, and that a mistake in the settings cannot cause it. |
| `security-secret-handling` | Functions that handle the value of a password, a token, a private key or another secret | Check that the value does not get into logs, errors or responses. |
| `security-unlimited-input` | Functions that read data from another system and set no limit on its size | Check whether a caller sets the limit. If none does, add one. |
| `security-sensitive-action` | Functions that delete data, change permissions, accounts or settings, or run programs | Check that each path to it goes through an access check. |
| `security-object-lookup` | Functions that find or change an object by an identifier from a request | Check that a user cannot reach the object of another user. |
| `security-input-check` | Functions that check or clean a value to make it safe | Look for values that pass the check and are still harmful, and for callers that skip it. |
| `security-custom-parser` | Functions that parse a format or a protocol by hand | Check what happens with broken, very long or hostile input. |
| `security-weaker-protection` | Functions that turn off or loosen a protection because of a setting or a special case | Check who can cause it, and whether the protection is on by default. |
| `security-trusted-claim` | Functions that base a decision on something the sender can fake, such as a header | Check what stops a false value. A header that a proxy sets is safe only if clients cannot reach the program without the proxy. |
| `security-outgoing-address` | Functions that connect or redirect to a server that somebody outside the program can choose | Check that the address cannot lead to an internal system or a hostile site. |
| `security-file-path` | Functions that use a file at a path that somebody outside the program can choose | Check that the path cannot leave the intended directory, also with `..` or a symbolic link. |
| `security-secret-output` | Functions that write a secret or personal data to a log, an error message or the screen | Remove it from the text, unless showing it is the purpose. |
| `security-costly-work` | Functions in which a small input can cause a lot of work, such as unpacking data | Check whether a caller sets a limit. If none does, add one. |

**[errors.yaml](questions/errors.yaml)**: find problems that the program does not report

| Question | What it finds | What to do with the matches |
|---|---|---|
| `errors-ignored-input` | Functions that ignore or replace a value that a user wrote, and do not say so | Many are intended or documented. If the user needs to know, report the value. |
| `errors-hidden-failure` | Functions that hide a failure from their caller | Many are intended. If the caller needs to know, return the failure, or say in the comment why it is ignored. |

**[docs.yaml](questions/docs.yaml)**: improve comments and documentation

| Question | What it finds | What to do with the matches |
|---|---|---|
| `docs-unneeded-comment` | Comments that say nothing new, on functions that are not exported | Delete the comment. |
| `docs-limitation` | Sections of the documentation that state a limitation | Collect them in one list. Name the directory of the documentation for users. In notes and design documents too many sections match, and old versions of the documentation are read too. |

### Choose what to review for security

The `security` questions ask what a function does. They do not ask whether it is vulnerable, because the answer often depends on another function, which the model does not see. Use them to choose the code to read in a large project:

1. Find the directories that matter in the whole project, with `-config <directory of this skill>/questions/security.yaml -only security-entry-point,security-access-rule,security-sensitive-action`.
2. Choose the other `security` questions that fit those directories, and ask them together with the first three about those directories only.
3. Read the code from the top of the list, with its callers. Then read the functions that match `security-entry-point` and `security-sensitive-action` but not `security-access-rule`, and look for the access check in their callers.

Use a linter or `grep` for problems with a fixed pattern, such as wide file permissions, weak encryption, certificate checks that are turned off and missing security headers.

Code that matches no question can still have a security problem.

## Keep a useful question

Suggest it for the project's `.vibekill.yaml`, so that `vibekill decide -diff` asks it about each change. Copy the question from its file, or the YAML that `-statement` prints.

- To choose the `threshold`, run it with `-v`, which lists all scores. Run it together with the other questions of the project, because they can change its scores a little.
- For a rule with exceptions, such as "only `src/api` talks to the network", add `skip-paths: [src/api]`.
