# What runs as root when the window asks for the rights of an administrator: it copies the service out of the app into a
# folder where only root can write, looks at the signature of that copy, and runs that same copy. A file that is changed
# in the app after this has opened it changes nothing here.
# Arguments: the folder, the program in the app, what its signature has to meet, the command for it and its arguments.
# It comes as an argument itself, out of the signed window, and loads no module.
# Its last word is one line on the standard output, the number of this process and the exit code: the window believes only
# the two together. Exit codes: 70 the folder is not for root alone, 71 the signature, 72 the program is no file that may
# be copied, 73 the copy could not be made, 74 this is not root; 1 the copy was killed or did not start; any other is the
# one of the copy.
%ENV = (PATH => "/usr/bin:/bin:/usr/sbin:/sbin", LC_ALL => "C");
# the system starts this with the rights of root, but still as the account that asked
($(, $)) = (0, "0 0");
($<, $>) = (0, 0);
# a key pressed in the terminal that the window was started from does not stop this in the middle
setpgrp 0, 0;
# what is started from here has no part in the answer
open my $answer, ">&", *STDOUT or exit 1;
open STDIN, "<", "/dev/null" or exit 1;
open STDOUT, ">", "/dev/null" or exit 1;
umask 077;
chdir "/";
my $most = 256 * 1024 * 1024;
my $copy = "";

sub leave {
  my ($code, $why) = @_;
  unlink $copy if $copy ne "";
  print STDERR "$why\n" if $why ne "";
  print $answer "mistgate $$ $code\n";
  close $answer;
  exit $code;
}

sub for_root_alone {
  my ($path) = @_;
  my @is = lstat $path;
  return 0 if !@is || !-d _ || $is[4] != 0 || $is[2] & 022;
  # an access list gives rights beside the mode: here only such that let nobody change anything
  my $read = "(?:list|search|read|execute|readattr|readextattr|readsecurity|synchronize|(?:file|directory|limit|only)_inherit)";
  open my $ls, "-|", "/bin/ls", "-lden", $path or return 0;
  my @lines = <$ls>;
  close $ls or return 0;
  return @lines > 0 && !grep { !/ (?:deny \S+|allow $read(?:,$read)*)$/ } @lines[1 .. $#lines];
}

leave(74, "this is not root") if $< != 0 || $> != 0 || $( !~ /^0(?: |\z)/ || $) !~ /^0(?: |\z)/;

# what is taken out of an argument is only what has its form: perl itself refuses to work with the rest here
my ($folder) = ($ARGV[0] || "") =~ m{^((?:/[A-Za-z0-9._-]+)+)\z};
my $source = $ARGV[1];
my ($requirement) = ($ARGV[2] || "") =~ /^([\x20-\x7e]+)\z/;
my @command = map { /^([A-Za-z0-9-]+)\z/ } @ARGV[3 .. $#ARGV];
leave(70, "arguments") if !$folder || $folder =~ m{/\.\.?(/|\z)} || !$source || !$requirement || !@command || @command != @ARGV - 3;
my @way = ("/");
my $path = "";
for my $name (grep { $_ ne "" } split m{/}, $folder) {
  $path .= "/$name";
  push @way, $path;
}
for my $above (@way[0 .. $#way - 1]) {
  leave(70, "$above is not for root alone") if !for_root_alone($above);
}
chmod 0755, $folder if mkdir $folder, 0700;
leave(70, "$folder is not for root alone") if !for_root_alone($folder);

# opened once: no link is followed, and a pipe in its place does not make this wait (O_RDONLY, O_NONBLOCK, O_NOFOLLOW)
sysopen my $in, $source, 0x4 | 0x100 or leave(72, "the program: $!");
my @is = stat $in;
leave(72, "the program is not a file") if !@is || !-f _;
leave(72, "the program has $is[7] bytes") if $is[7] < 1 || $is[7] > $most;

# O_WRONLY, O_CREAT, O_EXCL, O_NOFOLLOW
my $name = "$folder/.mistgate-new.$$." . time;
sysopen my $out, $name, 0x1 | 0x200 | 0x800 | 0x100, 0700 or leave(73, "the copy: $!");
$copy = $name;
my $total = 0;
while (1) {
  my $got = sysread $in, my $part, 1024 * 1024;
  leave(72, "the program: $!") if !defined $got;
  last if $got == 0;
  $total += $got;
  leave(72, "the program grows") if $total > $most;
  for (my $done = 0; $done < $got; ) {
    my $put = syswrite $out, $part, $got - $done, $done;
    leave(73, "the copy: $!") if !defined $put;
    $done += $put;
  }
}
close $in;
close $out or leave(73, "the copy: $!");

system { "/usr/bin/codesign" } "codesign", "--verify", "--strict", "-R=$requirement", $copy;
leave(71, "the signature is not the one of Mistgate") if $? != 0;

%ENV = ();
system { $copy } $copy, @command;
leave($? == -1 || $? & 127 ? 1 : $? >> 8, "");
