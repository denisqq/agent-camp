"""Real terminal smoke: navigation/validation/cancel must not install anything.
Run with CAMP_TEST_CLI=/absolute/path/to/camp python3 camp-cli/tests/setup_pty.py.
"""
import os,pty,subprocess,tempfile,time,select,fcntl,termios,struct,json
root=tempfile.mkdtemp(prefix='camp-wizard-pty-')
master,slave=pty.openpty();fcntl.ioctl(slave,termios.TIOCSWINSZ,struct.pack('HHHH',24,90,0,0))
env=os.environ.copy();env.update(HOME=root,USERPROFILE=root,XDG_CONFIG_HOME=root+'/config',CAMP_CLIENT_CONFIG_DIR=root+'/private',TERM='xterm-256color')
p=subprocess.Popen([os.environ.get('CAMP_TEST_CLI','/tmp/camp-wizard'),'setup'],stdin=slave,stdout=slave,stderr=slave,env=env,cwd=root);os.close(slave)
output=bytearray()
def wait_for(text):
 until=time.time()+8
 while time.time()<until:
  if text.encode() in output:return
  if select.select([master],[],[],0.1)[0]:
   try:output.extend(os.read(master,65536))
   except OSError:break
 raise AssertionError('missing terminal text: '+text+'\n'+output.decode(errors='replace')[-1000:])
wait_for('What would you like to do?');os.write(master,b'\r');wait_for('Where should Camp run?')
os.write(master,b'\x1b[B\r');wait_for('Camp server URL');os.write(master,b'bad-url\r');wait_for('Enter an http:// or https:// server URL')
os.write(master,b'\x03');p.wait(timeout=8)
assert p.returncode==0,p.returncode
assert not os.path.exists(root+'/private'),os.listdir(root)
print(json.dumps({'pty':'passed','navigation':'connection + invalid URL','cancel_exit':p.returncode,'installation_changes':False}))
os.close(master)
