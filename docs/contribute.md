---
title: Contributing & Development  
description: Information for contributors and developers.
tags:
  - contributing
  - development
  - community
  - open source
  - collaboration
---

# Contributing & Development

Found a bug, or have a feature request or a question? Open an [issue][issues-url]. Corrections to the documentation, and help for others in the issue tracker, are just as welcome as code.

The project is actively maintained. If you want to change code, please discuss the change in an issue first. Then see:

- [Local Development Guide](local-development.md): set up your environment, build the operator and run it on Kind
- [Testing Guide](integration-testing.md): run and write unit, integration and E2E tests
- [Pull Request Process](pull-request-process.md): commit messages, and what a pull request needs
- [How It Works](how_does_it_work.md): architecture overview
- [Releasing](releasing.md): how maintainers cut a release

The operator is written in Go with [controller-runtime](https://github.com/kubernetes-sigs/controller-runtime) and the Operator SDK. [CONTRIBUTING.md][contributing-url] lists the checks that run on every pull request.

[//]: # (common urls)
[contributing-url]: https://github.com/AbdelrhmanHamouda/locust-k8s-operator/blob/master/CONTRIBUTING.md
[issues-url]: https://github.com/AbdelrhmanHamouda/locust-k8s-operator/issues
