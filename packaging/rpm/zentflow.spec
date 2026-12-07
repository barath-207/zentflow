Name:           zentflow
Version:        %{zentflow_version}
Release:        1%{?dist}
Summary:        ZentFlow 2.0 local-network file transfer daemon and web UI
License:        MIT
URL:            https://github.com/barath-207/zentflow

%description
ZentFlow is a fast, secure local-network file transfer tool with an embedded web interface,
LAN discovery, pairing, chunked SHA-256 verification, and transfer resume.

%install
mkdir -p %{buildroot}%{_bindir}
install -m 0755 %{_sourcedir}/zentflow %{buildroot}%{_bindir}/zentflow

%files
%{_bindir}/zentflow

%changelog
* Tue Dec 08 2026 Barath S Saravanan <barath@zentflow.local> - 2.0.0-1
- ZentFlow 2.0 production release
