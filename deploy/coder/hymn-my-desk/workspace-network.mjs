import { lookup } from "node:dns/promises";
import net from "node:net";
import { networkInterfaces } from "node:os";

// Only the relay has interfaces on both networks. All destinations are fixed
// by the template and do not depend on bytes supplied by the workspace.
const id = process.env.HYMN_RELAY_ID;
const workspace = "desk-" + id;
const privateIP = (await lookup("relay-private-" + id, { family: 4 })).address;
const serviceIP = (await lookup("relay-services-" + id, { family: 4 })).address;
const interfaces = Object.values(networkInterfaces()).flat().map(iface => iface.address);
if (privateIP === serviceIP || ![privateIP, serviceIP].every(ip => interfaces.includes(ip))) {
  throw new Error("workspace relay interfaces could not be identified");
}

function forward(bind, port, target) {
  const server = net.createServer({ allowHalfOpen: true }, client => {
    const upstream = net.connect({ host: target, port, allowHalfOpen: true });
    client.on("error", () => upstream.destroy());
    upstream.on("error", () => client.destroy());
    client.on("close", () => upstream.destroy());
    upstream.on("close", () => client.destroy());
    client.pipe(upstream).pipe(client);
  });
  server.listen(port, bind);
}

for (const [port, service] of [[8080, "hymn"], [7080, "coder"], [3000, "forgejo"], [4000, "litellm"]]) {
  forward(privateIP, port, "hymn-svc-" + service);
}
forward(serviceIP, 2222, workspace);
forward(serviceIP, 3774, workspace);
