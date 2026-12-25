# Question library

These are questions for `vibekill decide`. None of them is asked until you choose it.

| File | What it reports |
|---|---|
| [hidden-error.yaml](hidden-error.yaml) | A function that hides a failure from its caller. |
| [unneeded-comment.yaml](unneeded-comment.yaml) | A comment above a function that is not exported, if the function is as easy to understand without it. |
| [weak-test.yaml](weak-test.yaml) | A test that would still pass if the behaviour in its name were broken. |

To try a question, download its file and give it to `-config`:

```sh
curl -O https://raw.githubusercontent.com/tsaarni/vibekill/main/decide/questions/hidden-error.yaml
vibekill decide -config hidden-error.yaml
```

To ask it on every run, copy the file into `.vibekill.yaml` of your project. If that already has a `questions` section, copy only the lines after `questions:`. Change the wording and the cutoff to fit your code.
