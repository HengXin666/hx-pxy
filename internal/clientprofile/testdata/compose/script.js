// profile script
function main(config, profileName) {
  config["proxy-groups"][0].proxies.push("DIRECT");
  config.rules.unshift("DOMAIN,script." + profileName.length + ".example,DIRECT");
  console.log("ok");
  return config;
}
