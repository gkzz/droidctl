# kubectl

[KEP-2379](https://www.k8s.dev/resources/keps/2379/) describes how kubectl finds executables on PATH. droidctl proposes preserving built-in command paths and leaving plugin management for a later release.

- [kubectl #1821](https://github.com/kubernetes/kubectl/issues/1821) is a lead for Windows PATH conflict handling.
- [kubectl #884](https://github.com/kubernetes/kubectl/issues/884) is a lead for flag ordering and command resolution.
- [kubernetes #74178](https://github.com/kubernetes/kubernetes/issues/74178) is a lead for plugin completion.

Inspect [kubectl source](https://github.com/kubernetes/kubectl) to see how it runs commands, checks plugins, tests those checks, and offers shell completion. Confirm source paths and pin the revision before using them as implementation evidence.
