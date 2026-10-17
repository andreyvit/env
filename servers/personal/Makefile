server=rhodes.tarantsov.com

default: configure
help: help-general

help-general:
	@echo "make preconfigure      initial pre-configuration of the server"
	@echo "make configure         reconfigure the server"
	@echo "make upgrade           reconfigure and force-upgrade the server"

preconfigure:
	ssh root@$(server) bash -s --  "$(server)" <serverconf.sh

configure:
	ssh $(server) bash -s -- "$(server)" <serverconf.sh

upgrade:
	ssh root@$(server) bash -s -- --upgrade "$(server)" <serverconf.sh

help: help-caddy
help-caddy:
	@echo "make caddy-logs        follow Caddy logs"
caddy-logs:
	ssh $(server) 'sudo journalctl -f -u caddy'
