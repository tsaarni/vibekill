# Question library

These are questions for `vibekill decide`. They are not part of the program, so none is asked until you choose it.

| File | What it reports |
|---|---|
| [hidden-error.yaml](hidden-error.yaml) | A function that hides a failure from its caller. |
| [unneeded-comment.yaml](unneeded-comment.yaml) | A comment above a function that is not exported, if the function is as easy to understand without it. |
| [weak-test.yaml](weak-test.yaml) | A test that would still pass if the behaviour in its name were broken. |

To ask a question once, save its file and give the path to `-config`, which can be repeated for several files:

```sh
curl -O https://raw.githubusercontent.com/tsaarni/vibekill/main/decide/questions/hidden-error.yaml
vibekill decide -config hidden-error.yaml
```

To ask it on every run, copy the file into `.vibekill.yaml` of your project. If that has a `questions` section already, copy only the lines after `questions:`. The copy is yours, so change the wording and the cutoff where they do not fit your code.
