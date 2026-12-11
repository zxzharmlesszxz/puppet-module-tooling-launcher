# PMTOOL_TEMPLATE_NAME

A schema-1 pmtool template starter. Edit this package to define your team's
baseline, contracts, audit checks and CI. No company repositories, keys, package
names or paths are included.

```sh
pmtool template-test --module .
```

This renders a temporary module and checks baseline integrity, then runs
`test/run.rb` with the documented JSON fixture. It does not run `audit.checks`
scripts automatically; exercise them explicitly in `test/run.rb`. It does not
modify a real module. Generation uses no Docker or network; Git is needed only
with --origin. By default, template-test uses the configured tools image for Ruby/ERB;
`--executor native` uses the job's installed tools instead.

## Layout and customization

- `template.yml`: schema version, files root, defaults, contracts, CI and audit policy.
- `config_defaults.yml`: one mapping per managed output, with ERB parameters.
- `moduleroot/`: matching `OUTPUT.erb` sources. The starter manages `.editorconfig`.
- `test/run.rb`: meaningful assertions against `PMTOOL_TEMPLATE_FIXTURE` JSON.
- `docs/SCHEMA.md`: authoring contract and examples.

All other module files remain module-owned. The starter enforces semantic module
versions, baseline integrity and no tracked ignored files. It does **not** implement
Puppet contract usage, spec inventory or resource coverage enforcement. Add your
tested helpers and policies before claiming those guarantees; see `pmtool docs templates`.
Extend the test suite whenever you add or change a contract or audit rule.

## Synchronize your CI to modules

Create your own CI in this template repository. To have `pmtool sync` manage
the module's CI caller, uncomment `ci` in `template.yml` and set the path for
each provider you use. Each path is relative to the template root.

```yaml
ci:
  gitlab: ci/puppet-module.yml
  github: .github/workflows/puppet-module.yml
```

For GitLab, the YAML file can include your team's CI/CD components. A template at
the repository root can also select a component in the same project directly:

```yaml
ci:
  gitlab:
    component: puppet-module
```

Put that component in `templates/puppet-module.yml` or
`templates/puppet-module/template.yml`. A GitHub reusable workflow needs
`workflow_call`. Configure credentials and Forge jobs in your CI. If a
GitHub workflow needs secrets passed from its caller, keep the caller under
module ownership and configure its secret mapping there.

A module can explicitly pick a different CI reference with `ci.use` in
`.sync.yml` or with `--ci`. With no CI selection for its provider, `pmtool sync`
leaves the module's existing CI files in place. See `pmtool docs templates` for
hosting and versioning rules.

## Connect and publish the repository

Create an empty GitLab/GitHub repository for this template, matching the selected
CI hosting. Supplying --origin URL to template-init initializes Git/main and
adds origin locally, without commits, tags, network access or pushes. The option
does not create the hosted project. It accepts credential-free
HTTP(S), SSH and SCP-style repository addresses. SSH origin setup does not enable
SSH template fetching. Preview records Origin without requiring Git; a Git setup
failure preserves generated files and any partial .git for inspection.

If generation omitted --origin, no local Git or remote was created. From this
package directory, replace the following example with its actual repository URL:

```sh
git init --initial-branch=main
git remote add origin https://git.example.com/team/PMTOOL_TEMPLATE_NAME.git
git remote -v
```

Use the template's own URL, not a module or launcher URL. For GitHub, use its
GitHub repository URL. If Git/origin already exists, inspect it instead of
repeating initialization or replacing a remote blindly. Review and test the files,
commit them, push main with its upstream. If you use pmtool's GitHub MR workflow for this
template, provide your own push workflow at `.github/workflows/template-test.yml`.
Wait for CI on that commit when configured. Then
publish an annotated version tag and wait for any configured tag CI. These are
template Git release steps. For subsequent template releases, use `pmtool mr`
from the pushed source branch to wait for CI and required review, merge, and
synchronize local main. Private template and CI access for modules is separate.

Publish the reviewed template with an immutable Git tag before selecting it:

```yaml
template:
  use: 'git.example.com/team/PMTOOL_TEMPLATE_NAME@v1.0.0'
```

Put that selection in the consuming module's `.sync.yml`. When the template
declares CI for the module's provider, it is pinned to the exact resolved
template revision. An explicit `ci.use` or `--ci` overrides that selection. For GitHub-hosted modules, use a GitHub-hosted reusable workflow.
GitLab project includes require the same GitLab server; see `pmtool docs templates`
for the supported public GitHub-to-GitLab remote include exception.

Keep Git tags and changelog as the version source; no VERSION file is generated.
The generator initializes Git only with explicit --origin; it never commits or pushes.
