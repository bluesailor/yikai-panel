# Only redistribute component files. A component root may already have been
# used to host sites, export databases, or save client connections.
function Test-BundleComponentFile([string]$RelativePath) {
    switch -Regex ($RelativePath.Replace('\','/')) {
        '^nginx/(nginx\.exe|conf/mime\.types|docs/(CHANGES(\.ru)?|[\w-]+\.md|(\w+\.)?LICEN[CS]E))$' { return $true }
        '^apache/2\.4\.39/(LICENSE|NOTICE|conf/mime\.types|(modules|bin/iconv)/[^/]+\.so|bin/[^/]+\.(dll|exe))$' { return $true }
        '^db-manager/vendor/adminer\.php$' { return $true }
        '^heidisql/((plugins/)?[^/]+\.dll|heidisql\.exe|plink(-[\d.]+)?\.exe|functions-[\w-]+\.ini|gpl\.txt|license\.txt|LICENSE-openssl|portable\.lock)$' { return $true }
        '^mysql/(5\.7|8\.0)/(LICENSE|COPYING|README|docs/(ChangeLog|INFO_BIN|INFO_SRC)|bin/[^/]+\.(dll|exe|pl)|lib/(plugin/)?[^/]+\.dll)$' { return $true }
        '^mysql/(5\.7|8\.0)/share/(dictionary\.txt|errmsg-utf8\.txt|[^/]+/errmsg\.sys|charsets/(README|[^/]+\.xml))$' { return $true }
        '^mysql/(5\.7|8\.0)/share/(fill_help_tables|innodb_memcached_config|install_rewriter|mysql_security_commands|mysql_sys_schema|mysql_system_tables_data|mysql_system_tables|mysql_system_users|mysql_test_data_timezone|uninstall_rewriter)\.sql$' { return $true }
        default { return $false }
    }
}
