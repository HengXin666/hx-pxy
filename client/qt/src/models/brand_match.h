// Product marks for hosts, rules, groups and nodes, matched once and cached so live views (2000 connections at
// 1 Hz) never re-match per tick. The matcher itself lives in HX-UI-Qt (HxBrands::brandFor); hxpxy_core does not
// link the QML library, so main.cpp installs it with setResolver() and tests install a fake.
// .agents/notes/implemented/feature/2026-12-19-client-c4-proxies-rules-connections.md
#pragma once

#include <QString>
#include <functional>

namespace brand {

using Resolver = std::function<QString(const QString &name)>;

// Installs the name -> slug matcher and drops every cached answer. Without one every lookup is "".
void setResolver(Resolver r);

// Slug for a free-form name ("🎥 Netflix", "CLAUDE"); "" when none. Cached by name.
QString forName(const QString &name);
// Slug for a host: its registrable label first ("www.youtube.com" -> "youtube", "a.b.co.uk" -> "b"), then the
// whole host as words; IPs and empty hosts give "". Cached by host.
QString forHost(const QString &host);
// Slug a rule's payload names: RULE-SET / GEOSITE / keyword by name, DOMAIN* by host, others "".
// `type` takes Mihomo's spelling (DOMAIN-SUFFIX) or hx-pxyd's (DomainSuffix).
QString forRule(const QString &type, const QString &payload);

// The label a host is known by: the part before its public suffix, lower case ("" for an IP or no dot).
QString hostKey(const QString &host);
// The flag emoji a node name starts with (a regional-indicator pair, spaces skipped), else "".
QString flagOf(const QString &name);
// The name without its leading flag and the spaces after it.
QString withoutFlag(const QString &name);

// How many times the resolver ran since the last setResolver (tests: the cache works).
int resolverCalls();

}  // namespace brand
